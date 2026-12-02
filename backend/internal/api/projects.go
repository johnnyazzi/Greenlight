package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// ---- audit log ----

type AuditEntry struct {
	ID         int64           `json:"id"`
	ProjectID  *int64          `json:"project_id"`
	EntityType string          `json:"entity_type"`
	EntityID   int64           `json:"entity_id"`
	Action     string          `json:"action"`
	Summary    string          `json:"summary"`
	Changes    json.RawMessage `json:"changes"`
	UserID     *int64          `json:"user_id"`
	UserName   *string         `json:"user_name"`
	CreatedAt  time.Time       `json:"created_at"`
}

// audit records a change. changes is marshalled to JSON (nil becomes {}).
func audit(ctx context.Context, c db.Conn, projectID int64, entityType string, entityID int64, action, summary string, changes any, userID int64) error {
	b := []byte("{}")
	if changes != nil {
		var err error
		if b, err = json.Marshal(changes); err != nil {
			return err
		}
	}
	_, err := c.InsertID(ctx, "audit_log",
		[]string{"project_id", "entity_type", "entity_id", "action", "summary", "changes", "user_id", "created_at"},
		projectID, entityType, entityID, action, clip(summary, 500), string(b), userID, now())
	return err
}

func (s *Server) queryAudit(ctx context.Context, where string, limit int, args ...any) ([]AuditEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT a.id, a.project_id, a.entity_type, a.entity_id, a.action, a.summary, a.changes,
		a.user_id, u.name, a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id
		WHERE `+where+` ORDER BY a.created_at DESC, a.id DESC OFFSET 0 ROWS FETCH NEXT ? ROWS ONLY`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		var changes string
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.EntityType, &a.EntityID, &a.Action, &a.Summary, &changes,
			&a.UserID, &a.UserName, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Changes = json.RawMessage(changes)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Server) projectActivity(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), id); err != nil {
		return err
	}
	out, err := s.queryAudit(r.Context(), "a.project_id = ?", 100, id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

// ---- projects ----

type Project struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsArchived  bool      `json:"is_archived"`
	CreatedAt   time.Time `json:"created_at"`
	CaseCount   int       `json:"case_count"`
	ActiveRuns  int       `json:"active_runs"`
}

const projectSelect = `SELECT p.id, p.name, p.description, p.is_archived, p.created_at,
	(SELECT COUNT(*) FROM test_cases c WHERE c.project_id = p.id AND c.is_deleted = ?),
	(SELECT COUNT(*) FROM test_runs t WHERE t.project_id = p.id AND t.is_completed = ?)
	FROM projects p`

func scanProject(sc interface{ Scan(...any) error }) (Project, error) {
	var p Project
	err := sc.Scan(&p.ID, &p.Name, &p.Description, &p.IsArchived, &p.CreatedAt, &p.CaseCount, &p.ActiveRuns)
	return p, err
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) error {
	q, args := projectSelect, []any{false, false}
	if u := currentUser(r); u.Role != auth.RoleAdmin {
		q += ` WHERE p.id IN (SELECT project_id FROM project_members WHERE user_id = ?)`
		args = append(args, u.ID)
	}
	rows, err := s.db.Query(r.Context(), q+` ORDER BY p.is_archived, p.name`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return err
		}
		out = append(out, p)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) loadProject(ctx context.Context, id int64) (Project, error) {
	p, err := scanProject(s.db.QueryRow(ctx, projectSelect+` WHERE p.id = ?`, false, false, id))
	if err != nil {
		return p, err
	}
	return p, s.checkAccess(ctx, id)
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadProject(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	u := currentUser(r)
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		id, err = c.InsertID(r.Context(), "projects", []string{"name", "description", "is_archived", "created_by", "created_at"},
			name, in.Description, false, u.ID, now())
		if err != nil {
			return err
		}
		if err := addMember(r.Context(), c, id, u.ID); err != nil {
			return err
		}
		return audit(r.Context(), c, id, "project", id, "created", "Created project "+name, nil, u.ID)
	})
	if err != nil {
		return err
	}
	p, err := s.loadProject(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, p)
	return nil
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadProject(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		IsArchived  *bool   `json:"is_archived"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		if p.Name, err = trimRequired("name", *in.Name, 255); err != nil {
			return err
		}
	}
	if in.Description != nil {
		p.Description = *in.Description
	}
	if in.IsArchived != nil {
		p.IsArchived = *in.IsArchived
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE projects SET name = ?, description = ?, is_archived = ? WHERE id = ?`,
			p.Name, p.Description, p.IsArchived, id); err != nil {
			return err
		}
		return audit(r.Context(), c, id, "project", id, "updated", "Updated project "+p.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

// deleteProject removes a project and everything in it, children first.
func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), id); err != nil {
		return err
	}
	var keys []string
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		rows, err := c.Query(r.Context(), `SELECT storage_key FROM attachments WHERE project_id = ?`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				rows.Close()
				return err
			}
			keys = append(keys, k)
		}
		rows.Close()
		stmts := []string{
			`DELETE FROM attachments WHERE project_id = ?`,
			`DELETE FROM results WHERE test_id IN (SELECT t.id FROM tests t JOIN test_runs r ON r.id = t.run_id WHERE r.project_id = ?)`,
			`DELETE FROM tests WHERE run_id IN (SELECT id FROM test_runs WHERE project_id = ?)`,
			`DELETE FROM test_runs WHERE project_id = ?`,
			`DELETE FROM test_plans WHERE project_id = ?`,
			`DELETE FROM case_field_values WHERE case_id IN (SELECT id FROM test_cases WHERE project_id = ?)`,
			`DELETE FROM custom_fields WHERE project_id = ?`,
			`DELETE FROM case_shared_steps WHERE case_id IN (SELECT id FROM test_cases WHERE project_id = ?)`,
			`DELETE FROM shared_steps WHERE project_id = ?`,
			`DELETE FROM test_cases WHERE project_id = ?`,
			`UPDATE sections SET parent_id = NULL WHERE project_id = ?`,
			`DELETE FROM sections WHERE project_id = ?`,
			`DELETE FROM milestones WHERE project_id = ?`,
			`DELETE FROM audit_log WHERE project_id = ?`,
			`DELETE FROM project_members WHERE project_id = ?`,
			`DELETE FROM projects WHERE id = ?`,
		}
		for _, q := range stmts {
			if _, err := c.Exec(r.Context(), q, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, k := range keys {
		_ = os.Remove(filepath.Join(s.cfg.DataDir, "attachments", k))
	}
	w.WriteHeader(204)
	return nil
}
