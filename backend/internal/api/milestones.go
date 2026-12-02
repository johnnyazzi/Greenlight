package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// ---- milestones ----

type Milestone struct {
	ID          int64      `json:"id"`
	ProjectID   int64      `json:"project_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	DueDate     *time.Time `json:"due_date"`
	IsCompleted bool       `json:"is_completed"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	RunCount    int        `json:"run_count"`
	Stats       Stats      `json:"stats"`
}

func (s *Server) queryMilestones(ctx context.Context, where string, args ...any) ([]Milestone, error) {
	rows, err := s.db.Query(ctx, `SELECT id, project_id, name, description, due_date, is_completed, completed_at, created_at
		FROM milestones WHERE `+where+` ORDER BY is_completed, due_date, id`, args...)
	if err != nil {
		return nil, err
	}
	out := []Milestone{}
	for rows.Next() {
		var m Milestone
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.Name, &m.Description, &m.DueDate, &m.IsCompleted, &m.CompletedAt, &m.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		st, n, err := s.aggregateRuns(ctx, "milestone_id = ?", out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Stats, out[i].RunCount = st, n
	}
	return out, nil
}

// aggregateRuns sums test status counts over the runs matching where.
func (s *Server) aggregateRuns(ctx context.Context, where string, args ...any) (Stats, int, error) {
	var st Stats
	rows, err := s.db.Query(ctx, `SELECT t.status, COUNT(*) FROM tests t
		WHERE t.run_id IN (SELECT id FROM test_runs WHERE `+where+`) GROUP BY t.status`, args...)
	if err != nil {
		return st, 0, err
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return st, 0, err
		}
		st.add(status, n)
	}
	rows.Close()
	st.finish()
	var runs int
	err = s.db.QueryRow(ctx, `SELECT COUNT(*) FROM test_runs WHERE `+where, args...).Scan(&runs)
	return st, runs, err
}

func (s *Server) loadMilestone(ctx context.Context, id int64) (Milestone, error) {
	ms, err := s.queryMilestones(ctx, "id = ?", id)
	if err != nil {
		return Milestone{}, err
	}
	if len(ms) == 0 {
		return Milestone{}, db.ErrNotFound
	}
	return ms[0], s.checkAccess(ctx, ms[0].ProjectID)
}

func (s *Server) listMilestones(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	ms, err := s.queryMilestones(r.Context(), "project_id = ?", pid)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ms)
	return nil
}

func (s *Server) getMilestone(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	m, err := s.loadMilestone(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, m)
	return nil
}

// parseDate accepts "2006-01-02" or RFC 3339. Empty means no date.
func parseDate(v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, v); err == nil {
			t = t.UTC()
			return &t, nil
		}
	}
	return nil, badRequest("dates must look like 2026-12-31")
}

func (s *Server) createMilestone(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		DueDate     string `json:"due_date"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	due, err := parseDate(in.DueDate)
	if err != nil {
		return err
	}
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		id, err = c.InsertID(r.Context(), "milestones", []string{"project_id", "name", "description", "due_date", "is_completed", "created_at"},
			pid, name, in.Description, due, false, now())
		if err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "milestone", id, "created", "Created milestone "+name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	m, err := s.loadMilestone(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, m)
	return nil
}

func (s *Server) updateMilestone(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	m, err := s.loadMilestone(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		DueDate     *string `json:"due_date"`
		IsCompleted *bool   `json:"is_completed"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		if m.Name, err = trimRequired("name", *in.Name, 255); err != nil {
			return err
		}
	}
	if in.Description != nil {
		m.Description = *in.Description
	}
	if in.DueDate != nil {
		if m.DueDate, err = parseDate(*in.DueDate); err != nil {
			return err
		}
	}
	if in.IsCompleted != nil && *in.IsCompleted != m.IsCompleted {
		m.IsCompleted = *in.IsCompleted
		if m.IsCompleted {
			t := now()
			m.CompletedAt = &t
		} else {
			m.CompletedAt = nil
		}
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE milestones SET name = ?, description = ?, due_date = ?, is_completed = ?, completed_at = ? WHERE id = ?`,
			m.Name, m.Description, m.DueDate, m.IsCompleted, m.CompletedAt, id); err != nil {
			return err
		}
		return audit(r.Context(), c, m.ProjectID, "milestone", id, "updated", "Updated milestone "+m.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	m, err = s.loadMilestone(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, m)
	return nil
}

func (s *Server) deleteMilestone(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	m, err := s.loadMilestone(r.Context(), id)
	if err != nil {
		return err
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		for _, q := range []string{
			`UPDATE test_runs SET milestone_id = NULL WHERE milestone_id = ?`,
			`UPDATE test_plans SET milestone_id = NULL WHERE milestone_id = ?`,
			`DELETE FROM milestones WHERE id = ?`,
		} {
			if _, err := c.Exec(r.Context(), q, id); err != nil {
				return err
			}
		}
		return audit(r.Context(), c, m.ProjectID, "milestone", id, "deleted", "Deleted milestone "+m.Name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// ---- test plans ----

type Plan struct {
	ID            int64      `json:"id"`
	ProjectID     int64      `json:"project_id"`
	MilestoneID   *int64     `json:"milestone_id"`
	MilestoneName *string    `json:"milestone_name"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	IsCompleted   bool       `json:"is_completed"`
	CompletedAt   *time.Time `json:"completed_at"`
	CreatedAt     time.Time  `json:"created_at"`
	RunCount      int        `json:"run_count"`
	Stats         Stats      `json:"stats"`
	Runs          []Run      `json:"runs,omitempty"`
}

func (s *Server) queryPlans(ctx context.Context, where string, args ...any) ([]Plan, error) {
	rows, err := s.db.Query(ctx, `SELECT p.id, p.project_id, p.milestone_id, m.name, p.name, p.description, p.is_completed, p.completed_at, p.created_at
		FROM test_plans p LEFT JOIN milestones m ON m.id = p.milestone_id
		WHERE `+where+` ORDER BY p.is_completed, p.created_at DESC, p.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := []Plan{}
	for rows.Next() {
		var p Plan
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.MilestoneID, &p.MilestoneName, &p.Name, &p.Description, &p.IsCompleted, &p.CompletedAt, &p.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		st, n, err := s.aggregateRuns(ctx, "plan_id = ?", out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Stats, out[i].RunCount = st, n
	}
	return out, nil
}

func (s *Server) loadPlan(ctx context.Context, id int64) (Plan, error) {
	ps, err := s.queryPlans(ctx, "p.id = ?", id)
	if err != nil {
		return Plan{}, err
	}
	if len(ps) == 0 {
		return Plan{}, db.ErrNotFound
	}
	return ps[0], s.checkAccess(ctx, ps[0].ProjectID)
}

func (s *Server) listPlans(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	where, args := "p.project_id = ?", []any{pid}
	if v := queryInt(r, "milestone_id"); v != nil {
		where += " AND p.milestone_id = ?"
		args = append(args, *v)
	}
	ps, err := s.queryPlans(r.Context(), where, args...)
	if err != nil {
		return err
	}
	writeJSON(w, 200, ps)
	return nil
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadPlan(r.Context(), id)
	if err != nil {
		return err
	}
	if p.Runs, err = s.queryRuns(r.Context(), "r.plan_id = ?", id); err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (s *Server) createPlan(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		MilestoneID *int64 `json:"milestone_id"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	in.MilestoneID = nz(in.MilestoneID)
	if err := s.validateRefs(r.Context(), pid, in.MilestoneID, nil, nil); err != nil {
		return err
	}
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		id, err = c.InsertID(r.Context(), "test_plans",
			[]string{"project_id", "milestone_id", "name", "description", "is_completed", "created_by", "created_at"},
			pid, in.MilestoneID, name, in.Description, false, currentUser(r).ID, now())
		if err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "plan", id, "created", "Created test plan "+name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	p, err := s.loadPlan(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, p)
	return nil
}

func (s *Server) updatePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadPlan(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		MilestoneID *int64  `json:"milestone_id"`
		IsCompleted *bool   `json:"is_completed"`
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
	milestoneChanged := false
	if in.MilestoneID != nil {
		p.MilestoneID = nz(in.MilestoneID)
		milestoneChanged = true
		if err := s.validateRefs(r.Context(), p.ProjectID, p.MilestoneID, nil, nil); err != nil {
			return err
		}
	}
	closing := in.IsCompleted != nil && *in.IsCompleted && !p.IsCompleted
	if in.IsCompleted != nil {
		p.IsCompleted = *in.IsCompleted
		if p.IsCompleted && p.CompletedAt == nil {
			t := now()
			p.CompletedAt = &t
		} else if !p.IsCompleted {
			p.CompletedAt = nil
		}
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE test_plans SET name = ?, description = ?, milestone_id = ?, is_completed = ?, completed_at = ? WHERE id = ?`,
			p.Name, p.Description, p.MilestoneID, p.IsCompleted, p.CompletedAt, id); err != nil {
			return err
		}
		if milestoneChanged {
			if _, err := c.Exec(r.Context(), `UPDATE test_runs SET milestone_id = ? WHERE plan_id = ?`, p.MilestoneID, id); err != nil {
				return err
			}
		}
		if closing { // closing a plan closes all of its runs
			if err := snapshotRuns(r.Context(), c, "plan_id = ? AND is_completed = ?", id, false); err != nil {
				return err
			}
			if _, err := c.Exec(r.Context(), `UPDATE test_runs SET is_completed = ?, completed_at = ? WHERE plan_id = ? AND is_completed = ?`,
				true, now(), id, false); err != nil {
				return err
			}
		}
		return audit(r.Context(), c, p.ProjectID, "plan", id, "updated", "Updated test plan "+p.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	p, err = s.loadPlan(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, p)
	return nil
}

func (s *Server) deletePlan(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadPlan(r.Context(), id)
	if err != nil {
		return err
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if err := deleteRuns(r.Context(), c, "plan_id = ?", id); err != nil {
			return err
		}
		if _, err := c.Exec(r.Context(), `DELETE FROM test_plans WHERE id = ?`, id); err != nil {
			return err
		}
		return audit(r.Context(), c, p.ProjectID, "plan", id, "deleted", "Deleted test plan "+p.Name+" and its runs", nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}
