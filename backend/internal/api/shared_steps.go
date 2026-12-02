package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// Shared steps: a named list of steps reused by many cases. A case stores a
// placeholder step {"shared_step_id": N}; editing the shared steps changes every case
// that uses them. Reads expand the placeholder (Step.Shared); test execution, frozen
// runs, exports and Jira issues use the flattened list.

type SharedStep struct {
	ID            int64     `json:"id"`
	ProjectID     int64     `json:"project_id"`
	Title         string    `json:"title"`
	Description   string    `json:"description"`
	Steps         []Step    `json:"steps"`
	UsedBy        int       `json:"used_by"`
	Cases         []caseRef `json:"cases,omitempty"`
	UpdatedByName *string   `json:"updated_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type caseRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

const sharedSelect = `SELECT s.id, s.project_id, s.title, s.description, s.steps, u.name, s.created_at, s.updated_at,
	(SELECT COUNT(*) FROM case_shared_steps x JOIN test_cases c ON c.id = x.case_id WHERE x.shared_step_id = s.id AND c.is_deleted = ?)
	FROM shared_steps s LEFT JOIN users u ON u.id = s.updated_by`

func scanShared(sc interface{ Scan(...any) error }) (SharedStep, error) {
	var x SharedStep
	var steps string
	err := sc.Scan(&x.ID, &x.ProjectID, &x.Title, &x.Description, &steps, &x.UpdatedByName, &x.CreatedAt, &x.UpdatedAt, &x.UsedBy)
	x.Steps = []Step{}
	_ = json.Unmarshal([]byte(steps), &x.Steps)
	return x, err
}

func (s *Server) loadShared(ctx context.Context, id int64) (SharedStep, error) {
	x, err := scanShared(s.db.QueryRow(ctx, sharedSelect+` WHERE s.id = ?`, false, id))
	if err != nil {
		return x, err
	}
	return x, s.checkAccess(ctx, x.ProjectID)
}

// sharedMap loads the given shared step sets by id.
func sharedMap(ctx context.Context, c db.Conn, ids []int64) (map[int64]SharedStep, error) {
	out := map[int64]SharedStep{}
	for _, chunk := range db.Chunks(dedupe(ids), db.MaxInList) {
		in, args := db.In(chunk)
		rows, err := c.Query(ctx, `SELECT id, project_id, title, steps FROM shared_steps WHERE id IN `+in, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var x SharedStep
			var steps string
			if err := rows.Scan(&x.ID, &x.ProjectID, &x.Title, &steps); err != nil {
				rows.Close()
				return nil, err
			}
			x.Steps = []Step{}
			_ = json.Unmarshal([]byte(steps), &x.Steps)
			out[x.ID] = x
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func sharedIDs(steps []Step) []int64 {
	var ids []int64
	for _, st := range steps {
		if st.SharedStepID != nil {
			ids = append(ids, *st.SharedStepID)
		}
	}
	return ids
}

// expandSteps fills in each placeholder's title and steps.
func expandSteps(steps []Step, m map[int64]SharedStep) []Step {
	out := make([]Step, len(steps))
	for i, st := range steps {
		out[i] = st
		if st.SharedStepID != nil {
			if sh, ok := m[*st.SharedStepID]; ok {
				out[i].SharedTitle, out[i].Shared = sh.Title, sh.Steps
			} else {
				out[i].SharedTitle, out[i].Shared = "(missing shared steps)", []Step{}
			}
		}
	}
	return out
}

// flattenSteps replaces placeholders (already expanded) with their steps. Each
// resulting step remembers which shared set it came from.
func flattenSteps(steps []Step) []Step {
	out := []Step{}
	for _, st := range steps {
		if st.SharedStepID == nil {
			out = append(out, Step{Content: st.Content, Expected: st.Expected})
			continue
		}
		for _, inner := range st.Shared {
			id := *st.SharedStepID
			out = append(out, Step{Content: inner.Content, Expected: inner.Expected, SharedStepID: &id, SharedTitle: st.SharedTitle})
		}
	}
	return out
}

// storageSteps is the form saved on a case: plain steps, or bare placeholders.
func storageSteps(steps []Step) []Step {
	out := make([]Step, 0, len(steps))
	for _, st := range steps {
		if st.SharedStepID != nil {
			id := *st.SharedStepID
			out = append(out, Step{SharedStepID: &id})
		} else {
			out = append(out, Step{Content: st.Content, Expected: st.Expected})
		}
	}
	return out
}

func syncCaseShared(ctx context.Context, c db.Conn, caseID int64, steps []Step) error {
	if _, err := c.Exec(ctx, `DELETE FROM case_shared_steps WHERE case_id = ?`, caseID); err != nil {
		return err
	}
	for _, id := range dedupe(sharedIDs(steps)) {
		if _, err := c.Exec(ctx, `INSERT INTO case_shared_steps (case_id, shared_step_id) VALUES (?, ?)`, caseID, id); err != nil {
			return err
		}
	}
	return nil
}

// cleanSteps drops empty steps and checks that only plain steps are used inside a
// shared step set (no nesting).
func cleanSharedSteps(in []Step) ([]Step, error) {
	out := []Step{}
	for _, st := range in {
		if st.SharedStepID != nil {
			return nil, badRequest("shared steps cannot contain other shared steps")
		}
		if strings.TrimSpace(st.Content) != "" || strings.TrimSpace(st.Expected) != "" {
			out = append(out, Step{Content: st.Content, Expected: st.Expected})
		}
	}
	if len(out) == 0 {
		return nil, badRequest("add at least one step")
	}
	if len(out) > 200 {
		return nil, badRequest("a shared step set can have at most 200 steps")
	}
	return out, nil
}

func (s *Server) listShared(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	rows, err := s.db.Query(r.Context(), sharedSelect+` WHERE s.project_id = ? ORDER BY s.title, s.id`, false, pid)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []SharedStep{}
	for rows.Next() {
		x, err := scanShared(rows)
		if err != nil {
			return err
		}
		out = append(out, x)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) getShared(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.loadShared(r.Context(), id)
	if err != nil {
		return err
	}
	rows, err := s.db.Query(r.Context(), `SELECT c.id, c.title FROM case_shared_steps x JOIN test_cases c ON c.id = x.case_id
		WHERE x.shared_step_id = ? AND c.is_deleted = ? ORDER BY c.id`, id, false)
	if err != nil {
		return err
	}
	defer rows.Close()
	x.Cases = []caseRef{}
	for rows.Next() {
		var c caseRef
		if err := rows.Scan(&c.ID, &c.Title); err != nil {
			return err
		}
		x.Cases = append(x.Cases, c)
	}
	writeJSON(w, 200, x)
	return rows.Err()
}

func (s *Server) createShared(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Steps       []Step `json:"steps"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	title, err := trimRequired("title", in.Title, 255)
	if err != nil {
		return err
	}
	steps, err := cleanSharedSteps(in.Steps)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(steps)
	u := currentUser(r)
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		t := now()
		var err error
		id, err = c.InsertID(r.Context(), "shared_steps",
			[]string{"project_id", "title", "description", "steps", "created_by", "updated_by", "created_at", "updated_at"},
			pid, title, in.Description, string(b), u.ID, u.ID, t, t)
		if err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "shared_step", id, "created", "Created shared steps "+title, nil, u.ID)
	})
	if err != nil {
		return err
	}
	x, err := s.loadShared(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, x)
	return nil
}

func (s *Server) updateShared(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.loadShared(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Steps       *[]Step `json:"steps"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	changes := map[string]change{}
	if in.Title != nil {
		t, err := trimRequired("title", *in.Title, 255)
		if err != nil {
			return err
		}
		if t != x.Title {
			changes["title"] = change{x.Title, t}
		}
		x.Title = t
	}
	if in.Description != nil {
		x.Description = *in.Description
	}
	if in.Steps != nil {
		steps, err := cleanSharedSteps(*in.Steps)
		if err != nil {
			return err
		}
		if fmt.Sprint(steps) != fmt.Sprint(x.Steps) {
			changes["steps"] = change{x.Steps, steps}
		}
		x.Steps = steps
	}
	b, _ := json.Marshal(x.Steps)
	u := currentUser(r)
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE shared_steps SET title = ?, description = ?, steps = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			x.Title, x.Description, string(b), u.ID, now(), id); err != nil {
			return err
		}
		return audit(r.Context(), c, x.ProjectID, "shared_step", id, "updated",
			fmt.Sprintf("Updated shared steps %s (used by %d cases)", x.Title, x.UsedBy), changes, u.ID)
	})
	if err != nil {
		return err
	}
	x, err = s.loadShared(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, x)
	return nil
}

// deleteShared removes a shared step set. Cases that used it keep a plain copy of
// its steps, so no test content is lost.
func (s *Server) deleteShared(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.loadShared(r.Context(), id)
	if err != nil {
		return err
	}
	u := currentUser(r)
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		rows, err := c.Query(r.Context(), `SELECT c.id, c.steps FROM case_shared_steps x JOIN test_cases c ON c.id = x.case_id WHERE x.shared_step_id = ?`, id)
		if err != nil {
			return err
		}
		type pending struct {
			id    int64
			steps []Step
		}
		var todo []pending
		for rows.Next() {
			var p pending
			var raw string
			if err := rows.Scan(&p.id, &raw); err != nil {
				rows.Close()
				return err
			}
			_ = json.Unmarshal([]byte(raw), &p.steps)
			todo = append(todo, p)
		}
		rows.Close()
		for _, p := range todo {
			var out []Step
			for _, st := range p.steps {
				if st.SharedStepID != nil && *st.SharedStepID == id {
					out = append(out, x.Steps...)
				} else {
					out = append(out, st)
				}
			}
			b, _ := json.Marshal(storageSteps(out))
			if _, err := c.Exec(r.Context(), `UPDATE test_cases SET steps = ?, updated_by = ?, updated_at = ? WHERE id = ?`, string(b), u.ID, now(), p.id); err != nil {
				return err
			}
			if err := audit(r.Context(), c, x.ProjectID, "case", p.id, "updated", "Shared steps "+x.Title+" were deleted; their steps were copied into C"+itoa(p.id),
				map[string]change{"steps": {"shared steps: " + x.Title, x.Steps}}, u.ID); err != nil {
				return err
			}
		}
		for _, q := range []string{`DELETE FROM case_shared_steps WHERE shared_step_id = ?`, `DELETE FROM shared_steps WHERE id = ?`} {
			if _, err := c.Exec(r.Context(), q, id); err != nil {
				return err
			}
		}
		return audit(r.Context(), c, x.ProjectID, "shared_step", id, "deleted",
			fmt.Sprintf("Deleted shared steps %s (copied into %d cases)", x.Title, len(todo)), nil, u.ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
