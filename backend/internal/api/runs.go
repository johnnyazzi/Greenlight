package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

const (
	StatusUntested = "untested"
	StatusPassed   = "passed"
	StatusFailed   = "failed"
	StatusBlocked  = "blocked"
	StatusRetest   = "retest"
	StatusSkipped  = "skipped"
)

// ResultStatuses are the statuses a tester can record.
var ResultStatuses = []string{StatusPassed, StatusFailed, StatusBlocked, StatusRetest, StatusSkipped}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Stats summarises test statuses for a run, plan or milestone.
type Stats struct {
	Total    int `json:"total"`
	Untested int `json:"untested"`
	Passed   int `json:"passed"`
	Failed   int `json:"failed"`
	Blocked  int `json:"blocked"`
	Retest   int `json:"retest"`
	Skipped  int `json:"skipped"`
	// Percentages, 0-100.
	PassRate int `json:"pass_rate"`
	Progress int `json:"progress"`
}

func (st *Stats) add(status string, n int) {
	st.Total += n
	switch status {
	case StatusUntested:
		st.Untested += n
	case StatusPassed:
		st.Passed += n
	case StatusFailed:
		st.Failed += n
	case StatusBlocked:
		st.Blocked += n
	case StatusRetest:
		st.Retest += n
	case StatusSkipped:
		st.Skipped += n
	}
}

func (st *Stats) merge(o Stats) {
	st.Total += o.Total
	st.Untested += o.Untested
	st.Passed += o.Passed
	st.Failed += o.Failed
	st.Blocked += o.Blocked
	st.Retest += o.Retest
	st.Skipped += o.Skipped
}

func (st *Stats) finish() {
	if st.Total > 0 {
		st.PassRate = st.Passed * 100 / st.Total
		st.Progress = (st.Total - st.Untested) * 100 / st.Total
	} else {
		st.PassRate, st.Progress = 0, 0
	}
}

// runStats returns per-run status counts for the given runs.
func runStats(ctx context.Context, c db.Conn, runIDs []int64) (map[int64]Stats, error) {
	out := map[int64]Stats{}
	if len(runIDs) == 0 {
		return out, nil
	}
	for _, chunk := range db.Chunks(runIDs, db.MaxInList) {
		in, args := db.In(chunk)
		rows, err := c.Query(ctx, `SELECT run_id, status, COUNT(*) FROM tests WHERE run_id IN `+in+` GROUP BY run_id, status`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var status string
			var n int
			if err := rows.Scan(&id, &status, &n); err != nil {
				rows.Close()
				return nil, err
			}
			st := out[id]
			st.add(status, n)
			out[id] = st
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for id, st := range out {
		st.finish()
		out[id] = st
	}
	return out, nil
}

// ---- runs ----

type Run struct {
	ID             int64      `json:"id"`
	ProjectID      int64      `json:"project_id"`
	MilestoneID    *int64     `json:"milestone_id"`
	MilestoneName  *string    `json:"milestone_name"`
	PlanID         *int64     `json:"plan_id"`
	PlanName       *string    `json:"plan_name"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	AssignedTo     *int64     `json:"assigned_to"`
	AssignedToName *string    `json:"assigned_to_name"`
	IsCompleted    bool       `json:"is_completed"`
	CompletedAt    *time.Time `json:"completed_at"`
	CreatedBy      *int64     `json:"created_by"`
	CreatedAt      time.Time  `json:"created_at"`
	Stats          Stats      `json:"stats"`
}

const runSelect = `SELECT r.id, r.project_id, r.milestone_id, m.name, r.plan_id, p.name, r.name, r.description,
	r.assigned_to, u.name, r.is_completed, r.completed_at, r.created_by, r.created_at
	FROM test_runs r
	LEFT JOIN milestones m ON m.id = r.milestone_id
	LEFT JOIN test_plans p ON p.id = r.plan_id
	LEFT JOIN users u ON u.id = r.assigned_to`

func (s *Server) queryRuns(ctx context.Context, where string, args ...any) ([]Run, error) {
	rows, err := s.db.Query(ctx, runSelect+` WHERE `+where+` ORDER BY r.is_completed, r.created_at DESC, r.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	out := []Run{}
	var ids []int64
	for rows.Next() {
		var x Run
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.MilestoneID, &x.MilestoneName, &x.PlanID, &x.PlanName, &x.Name, &x.Description,
			&x.AssignedTo, &x.AssignedToName, &x.IsCompleted, &x.CompletedAt, &x.CreatedBy, &x.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, x)
		ids = append(ids, x.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	stats, err := runStats(ctx, s.db.Conn, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Stats = stats[out[i].ID]
	}
	return out, nil
}

func (s *Server) loadRun(ctx context.Context, id int64) (Run, error) {
	runs, err := s.queryRuns(ctx, "r.id = ?", id)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, db.ErrNotFound
	}
	return runs[0], s.checkAccess(ctx, runs[0].ProjectID)
}

func (s *Server) listRuns(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	where := []string{"r.project_id = ?"}
	args := []any{pid}
	switch r.URL.Query().Get("status") {
	case "open":
		where = append(where, "r.is_completed = ?")
		args = append(args, false)
	case "completed":
		where = append(where, "r.is_completed = ?")
		args = append(args, true)
	}
	if v := queryInt(r, "milestone_id"); v != nil {
		where = append(where, "r.milestone_id = ?")
		args = append(args, *v)
	}
	if v := queryInt(r, "plan_id"); v != nil {
		where = append(where, "r.plan_id = ?")
		args = append(args, *v)
	}
	if r.URL.Query().Get("standalone") == "true" {
		where = append(where, "r.plan_id IS NULL")
	}
	runs, err := s.queryRuns(r.Context(), strings.Join(where, " AND "), args...)
	if err != nil {
		return err
	}
	writeJSON(w, 200, runs)
	return nil
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, run)
	return nil
}

// validateRefs checks that milestone/plan/user ids exist and belong to the project.
func (s *Server) validateRefs(ctx context.Context, projectID int64, milestoneID, planID, userID *int64) error {
	var n int
	if milestoneID != nil {
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM milestones WHERE id = ? AND project_id = ?`, *milestoneID, projectID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return badRequest("milestone not found in this project")
		}
	}
	if planID != nil {
		if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM test_plans WHERE id = ? AND project_id = ?`, *planID, projectID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return badRequest("test plan not found in this project")
		}
	}
	if userID != nil {
		return s.checkAssignable(ctx, projectID, *userID)
	}
	return nil
}

// nz turns a zero id into nil so clients can send 0 to clear a reference.
func nz(p *int64) *int64 {
	if p == nil || *p == 0 {
		return nil
	}
	return p
}

func (s *Server) createRun(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		MilestoneID *int64  `json:"milestone_id"`
		PlanID      *int64  `json:"plan_id"`
		AssignedTo  *int64  `json:"assigned_to"`
		IncludeAll  bool    `json:"include_all"`
		CaseIDs     []int64 `json:"case_ids"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	in.MilestoneID, in.PlanID, in.AssignedTo = nz(in.MilestoneID), nz(in.PlanID), nz(in.AssignedTo)
	if err := s.validateRefs(r.Context(), pid, in.MilestoneID, in.PlanID, in.AssignedTo); err != nil {
		return err
	}
	if in.PlanID != nil {
		plan, err := s.loadPlan(r.Context(), *in.PlanID)
		if err != nil {
			return err
		}
		if plan.IsCompleted {
			return badRequest("this test plan is closed")
		}
		if in.MilestoneID == nil {
			in.MilestoneID = plan.MilestoneID
		}
	}
	caseIDs, err := s.resolveCaseIDs(r.Context(), pid, in.IncludeAll, in.CaseIDs)
	if err != nil {
		return err
	}
	if len(caseIDs) == 0 {
		return badRequest("select at least one test case for the run")
	}
	u := currentUser(r)
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		id, err = c.InsertID(r.Context(), "test_runs",
			[]string{"project_id", "milestone_id", "plan_id", "name", "description", "assigned_to", "is_completed", "created_by", "created_at"},
			pid, in.MilestoneID, in.PlanID, name, in.Description, in.AssignedTo, false, u.ID, now())
		if err != nil {
			return err
		}
		if err := addTests(r.Context(), c, id, caseIDs, in.AssignedTo); err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "run", id, "created", fmt.Sprintf("Created run R%d: %s (%d tests)", id, name, len(caseIDs)), nil, u.ID)
	})
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, run)
	return nil
}

// resolveCaseIDs returns the live case ids for a run, checking they belong to the project.
func (s *Server) resolveCaseIDs(ctx context.Context, projectID int64, all bool, ids []int64) ([]int64, error) {
	queries := [][]any{}
	var where []string
	if all {
		where = []string{""}
		queries = append(queries, nil)
	} else {
		if len(ids) == 0 {
			return nil, nil
		}
		if len(ids) > 5000 {
			return nil, badRequest("too many cases in one request (max 5000)")
		}
		for _, chunk := range db.Chunks(dedupe(ids), db.MaxInList) {
			in, args := db.In(chunk)
			where = append(where, " AND id IN "+in)
			queries = append(queries, args)
		}
	}
	var out []int64
	for i, args := range queries {
		rows, err := s.db.Query(ctx, `SELECT id FROM test_cases WHERE project_id = ? AND is_deleted = ?`+where[i]+` ORDER BY id`,
			append([]any{projectID, false}, args...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if !all && len(out) != len(dedupe(ids)) {
		return nil, badRequest("some case ids were not found in this project")
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func dedupe(ids []int64) []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func addTests(ctx context.Context, c db.Conn, runID int64, caseIDs []int64, assignee *int64) error {
	t := now()
	for _, cid := range caseIDs {
		if _, err := c.Exec(ctx, `INSERT INTO tests (run_id, case_id, assigned_to, status, updated_at) VALUES (?, ?, ?, ?, ?)`,
			runID, cid, assignee, StatusUntested, t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) updateRun(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		MilestoneID *int64  `json:"milestone_id"`
		AssignedTo  *int64  `json:"assigned_to"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		if run.Name, err = trimRequired("name", *in.Name, 255); err != nil {
			return err
		}
	}
	if in.Description != nil {
		run.Description = *in.Description
	}
	if in.MilestoneID != nil {
		run.MilestoneID = nz(in.MilestoneID)
	}
	if in.AssignedTo != nil {
		run.AssignedTo = nz(in.AssignedTo)
	}
	if err := s.validateRefs(r.Context(), run.ProjectID, run.MilestoneID, nil, run.AssignedTo); err != nil {
		return err
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE test_runs SET name = ?, description = ?, milestone_id = ?, assigned_to = ? WHERE id = ?`,
			run.Name, run.Description, run.MilestoneID, run.AssignedTo, id); err != nil {
			return err
		}
		return audit(r.Context(), c, run.ProjectID, "run", id, "updated", "Updated run R"+itoa(id)+": "+run.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	run, err = s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, run)
	return nil
}

func (s *Server) closeRun(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	if run.IsCompleted {
		return badRequest("run is already closed")
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if err := snapshotRuns(r.Context(), c, "id = ?", id); err != nil {
			return err
		}
		if _, err := c.Exec(r.Context(), `UPDATE test_runs SET is_completed = ?, completed_at = ? WHERE id = ?`, true, now(), id); err != nil {
			return err
		}
		return audit(r.Context(), c, run.ProjectID, "run", id, "closed", "Closed run R"+itoa(id)+": "+run.Name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	run, err = s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, run)
	return nil
}

func deleteRuns(ctx context.Context, c db.Conn, where string, args ...any) error {
	sub := `SELECT id FROM test_runs WHERE ` + where
	if _, err := c.Exec(ctx, `DELETE FROM results WHERE test_id IN (SELECT id FROM tests WHERE run_id IN (`+sub+`))`, args...); err != nil {
		return err
	}
	if _, err := c.Exec(ctx, `DELETE FROM tests WHERE run_id IN (`+sub+`)`, args...); err != nil {
		return err
	}
	_, err := c.Exec(ctx, `DELETE FROM test_runs WHERE `+where, args...)
	return err
}

func (s *Server) deleteRun(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if err := deleteRuns(r.Context(), c, "id = ?", id); err != nil {
			return err
		}
		return audit(r.Context(), c, run.ProjectID, "run", id, "deleted", "Deleted run R"+itoa(id)+": "+run.Name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// setRunCases replaces the set of cases in an open run. Removed cases lose their results.
func (s *Server) setRunCases(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	if run.IsCompleted {
		return badRequest("run is closed")
	}
	var in struct {
		CaseIDs []int64 `json:"case_ids"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	want, err := s.resolveCaseIDs(r.Context(), run.ProjectID, false, in.CaseIDs)
	if err != nil {
		return err
	}
	if len(want) == 0 {
		return badRequest("a run needs at least one test case")
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		rows, err := c.Query(r.Context(), `SELECT case_id FROM tests WHERE run_id = ?`, id)
		if err != nil {
			return err
		}
		have := map[int64]bool{}
		for rows.Next() {
			var cid int64
			if err := rows.Scan(&cid); err != nil {
				rows.Close()
				return err
			}
			have[cid] = true
		}
		rows.Close()
		wantSet := map[int64]bool{}
		var add []int64
		for _, cid := range want {
			wantSet[cid] = true
			if !have[cid] {
				add = append(add, cid)
			}
		}
		var remove []int64
		for cid := range have {
			if !wantSet[cid] {
				remove = append(remove, cid)
			}
		}
		for _, chunk := range db.Chunks(remove, db.MaxInList) {
			in, args := db.In(chunk)
			args = append([]any{id}, args...)
			if _, err := c.Exec(r.Context(), `DELETE FROM results WHERE test_id IN (SELECT id FROM tests WHERE run_id = ? AND case_id IN `+in+`)`, args...); err != nil {
				return err
			}
			if _, err := c.Exec(r.Context(), `DELETE FROM tests WHERE run_id = ? AND case_id IN `+in, args...); err != nil {
				return err
			}
		}
		if err := addTests(r.Context(), c, id, add, run.AssignedTo); err != nil {
			return err
		}
		return audit(r.Context(), c, run.ProjectID, "run", id, "updated",
			fmt.Sprintf("Changed cases in run R%d: +%d / -%d", id, len(add), len(remove)), nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	run, err = s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, run)
	return nil
}

// ---- tests (a case inside a run) ----

type Test struct {
	ID             int64     `json:"id"`
	ProjectID      int64     `json:"project_id"`
	RunID          int64     `json:"run_id"`
	CaseID         int64     `json:"case_id"`
	Title          string    `json:"title"`
	SectionID      *int64    `json:"section_id"`
	SectionName    *string   `json:"section_name"`
	Priority       string    `json:"priority"`
	Type           string    `json:"type"`
	Refs           string    `json:"refs"`
	IsAutomated    bool      `json:"is_automated"`
	AssignedTo     *int64    `json:"assigned_to"`
	AssignedToName *string   `json:"assigned_to_name"`
	Status         string    `json:"status"`
	UpdatedAt      time.Time `json:"updated_at"`
	CaseDeleted    bool      `json:"case_deleted"`
	// Frozen is true when the case content below comes from the snapshot taken
	// when the run was closed, rather than the live case.
	Frozen bool `json:"frozen"`
	// Case content; only filled for a single test (GET /tests/{id}).
	Preconditions  string         `json:"preconditions,omitempty"`
	Steps          []Step         `json:"steps,omitempty"`
	ExpectedResult string         `json:"expected_result,omitempty"`
	CustomFields   map[string]any `json:"custom_fields,omitempty"`
}

// caseSnapshot is the copy of a case stored on each test when its run closes,
// so later edits to the case do not rewrite what was actually tested.
type caseSnapshot struct {
	Title          string         `json:"title"`
	SectionName    *string        `json:"section_name"`
	Priority       string         `json:"priority"`
	Type           string         `json:"type"`
	Refs           string         `json:"refs"`
	IsAutomated    bool           `json:"is_automated"`
	Preconditions  string         `json:"preconditions"`
	Steps          []Step         `json:"steps"`
	ExpectedResult string         `json:"expected_result"`
	CustomFields   map[string]any `json:"custom_fields"`
}

const testSelect = `SELECT t.id, r.project_id, t.run_id, t.case_id, c.title, c.section_id, s.name, c.priority, c.case_type, c.refs, c.is_automated,
	t.assigned_to, u.name, t.status, t.updated_at, c.is_deleted, c.preconditions, c.steps, c.expected_result, t.case_snapshot
	FROM tests t
	JOIN test_runs r ON r.id = t.run_id
	JOIN test_cases c ON c.id = t.case_id
	LEFT JOIN sections s ON s.id = c.section_id
	LEFT JOIN users u ON u.id = t.assigned_to`

func scanTest(sc interface{ Scan(...any) error }) (Test, error) {
	var t Test
	var steps string
	var snap *string
	err := sc.Scan(&t.ID, &t.ProjectID, &t.RunID, &t.CaseID, &t.Title, &t.SectionID, &t.SectionName, &t.Priority, &t.Type, &t.Refs, &t.IsAutomated,
		&t.AssignedTo, &t.AssignedToName, &t.Status, &t.UpdatedAt, &t.CaseDeleted, &t.Preconditions, &steps, &t.ExpectedResult, &snap)
	if err != nil {
		return t, err
	}
	_ = json.Unmarshal([]byte(steps), &t.Steps)
	if snap != nil {
		var cs caseSnapshot
		if json.Unmarshal([]byte(*snap), &cs) == nil {
			t.Frozen = true
			t.Title, t.SectionName, t.Priority, t.Type, t.Refs, t.IsAutomated = cs.Title, cs.SectionName, cs.Priority, cs.Type, cs.Refs, cs.IsAutomated
			t.Preconditions, t.Steps, t.ExpectedResult, t.CustomFields = cs.Preconditions, cs.Steps, cs.ExpectedResult, cs.CustomFields
		}
	}
	return t, nil
}

func (s *Server) loadTest(ctx context.Context, id int64) (Test, error) {
	t, err := scanTest(s.db.QueryRow(ctx, testSelect+` WHERE t.id = ?`, id))
	if err != nil {
		return t, err
	}
	if err := s.checkAccess(ctx, t.ProjectID); err != nil {
		return t, err
	}
	if !t.Frozen { // live case: expand shared steps and load custom values
		m, err := sharedMap(ctx, s.db.Conn, sharedIDs(t.Steps))
		if err != nil {
			return t, err
		}
		t.Steps = flattenSteps(expandSteps(t.Steps, m))
		custom, err := loadCustomValues(ctx, s.db.Conn, []int64{t.CaseID})
		if err != nil {
			return t, err
		}
		t.CustomFields = custom[t.CaseID]
	}
	return t, nil
}

// snapshotRuns stores a copy of each case on the tests of the runs matching where
// (a condition on test_runs). Tests that already have a snapshot are left alone.
func snapshotRuns(ctx context.Context, c db.Conn, where string, args ...any) error {
	rows, err := c.Query(ctx, `SELECT t.id, t.case_id, c.title, s.name, c.priority, c.case_type, c.refs, c.is_automated,
		c.preconditions, c.steps, c.expected_result
		FROM tests t JOIN test_cases c ON c.id = t.case_id LEFT JOIN sections s ON s.id = c.section_id
		WHERE t.case_snapshot IS NULL AND t.run_id IN (SELECT id FROM test_runs WHERE `+where+`)`, args...)
	if err != nil {
		return err
	}
	type pending struct {
		id, caseID int64
		snap       caseSnapshot
	}
	var todo []pending
	var caseIDs, shared []int64
	for rows.Next() {
		var p pending
		var steps string
		cs := &p.snap
		if err := rows.Scan(&p.id, &p.caseID, &cs.Title, &cs.SectionName, &cs.Priority, &cs.Type, &cs.Refs, &cs.IsAutomated,
			&cs.Preconditions, &steps, &cs.ExpectedResult); err != nil {
			rows.Close()
			return err
		}
		cs.Steps = []Step{}
		_ = json.Unmarshal([]byte(steps), &cs.Steps)
		todo = append(todo, p)
		caseIDs = append(caseIDs, p.caseID)
		shared = append(shared, sharedIDs(cs.Steps)...)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	m, err := sharedMap(ctx, c, shared)
	if err != nil {
		return err
	}
	custom, err := loadCustomValues(ctx, c, dedupe(caseIDs))
	if err != nil {
		return err
	}
	for _, p := range todo {
		p.snap.Steps = flattenSteps(expandSteps(p.snap.Steps, m))
		p.snap.CustomFields = custom[p.caseID]
		b, err := json.Marshal(p.snap)
		if err != nil {
			return err
		}
		if _, err := c.Exec(ctx, `UPDATE tests SET case_snapshot = ? WHERE id = ?`, string(b), p.id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) listTests(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadRun(r.Context(), id); err != nil {
		return err
	}
	where := []string{"t.run_id = ?"}
	args := []any{id}
	if v := r.URL.Query().Get("status"); v != "" {
		where = append(where, "t.status = ?")
		args = append(args, v)
	}
	if v := queryInt(r, "assigned_to"); v != nil {
		where = append(where, "t.assigned_to = ?")
		args = append(args, *v)
	}
	rows, err := s.db.Query(r.Context(), testSelect+` WHERE `+strings.Join(where, " AND ")+` ORDER BY s.sort_order, c.section_id, c.id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Test{}
	for rows.Next() {
		t, err := scanTest(rows)
		if err != nil {
			return err
		}
		t.Preconditions, t.Steps, t.ExpectedResult = "", nil, ""
		out = append(out, t)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) getTest(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.loadTest(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, t)
	return nil
}

func (s *Server) updateTest(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.loadTest(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		AssignedTo *int64 `json:"assigned_to"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	in.AssignedTo = nz(in.AssignedTo)
	if err := s.validateRefs(r.Context(), t.ProjectID, nil, nil, in.AssignedTo); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE tests SET assigned_to = ? WHERE id = ?`, in.AssignedTo, t.ID); err != nil {
		return err
	}
	t, err = s.loadTest(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, t)
	return nil
}

// ---- results ----

type Result struct {
	ID            int64     `json:"id"`
	TestID        int64     `json:"test_id"`
	RunID         int64     `json:"run_id"`
	RunName       string    `json:"run_name"`
	CaseID        int64     `json:"case_id"`
	Status        string    `json:"status"`
	Comment       string    `json:"comment"`
	Defects       []string  `json:"defects"`
	Version       string    `json:"version"`
	Elapsed       string    `json:"elapsed"`
	CreatedBy     *int64    `json:"created_by"`
	CreatedByName *string   `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
}

func (s *Server) queryResults(ctx context.Context, where string, args ...any) ([]Result, error) {
	rows, err := s.db.Query(ctx, `SELECT x.id, x.test_id, t.run_id, r.name, t.case_id, x.status, x.comment, x.defects, x.version, x.elapsed,
		x.created_by, u.name, x.created_at
		FROM results x
		JOIN tests t ON t.id = x.test_id
		JOIN test_runs r ON r.id = t.run_id
		LEFT JOIN users u ON u.id = x.created_by
		WHERE `+where+` ORDER BY x.created_at DESC, x.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Result{}
	for rows.Next() {
		var x Result
		var defects string
		if err := rows.Scan(&x.ID, &x.TestID, &x.RunID, &x.RunName, &x.CaseID, &x.Status, &x.Comment, &defects, &x.Version, &x.Elapsed,
			&x.CreatedBy, &x.CreatedByName, &x.CreatedAt); err != nil {
			return nil, err
		}
		x.Defects = splitTags(defects)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Server) listResults(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadTest(r.Context(), id); err != nil {
		return err
	}
	out, err := s.queryResults(r.Context(), "x.test_id = ?", id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

type resultInput struct {
	CaseID     int64    `json:"case_id,omitempty"` // only for the by-case bulk endpoint
	Status     string   `json:"status"`
	Comment    string   `json:"comment"`
	Defects    []string `json:"defects"`
	Version    string   `json:"version"`
	Elapsed    string   `json:"elapsed"`
	AssignedTo *int64   `json:"assigned_to"`
}

func (in resultInput) validate() error {
	if !oneOf(in.Status, ResultStatuses) {
		return badRequest("status must be one of " + strings.Join(ResultStatuses, ", "))
	}
	return nil
}

func normalizeDefects(d []string) string {
	seen := map[string]bool{}
	var out []string
	for _, x := range d {
		for _, part := range strings.Split(x, ",") {
			part = strings.TrimSpace(part)
			if part != "" && !seen[part] {
				seen[part] = true
				out = append(out, part)
			}
		}
	}
	return clip(strings.Join(out, ","), 500)
}

func insertResult(ctx context.Context, c db.Conn, testID int64, in resultInput, userID int64) (int64, error) {
	t := now()
	id, err := c.InsertID(ctx, "results",
		[]string{"test_id", "status", "comment", "defects", "version", "elapsed", "created_by", "created_at"},
		testID, in.Status, in.Comment, normalizeDefects(in.Defects), clip(in.Version, 100), clip(in.Elapsed, 50), userID, t)
	if err != nil {
		return 0, err
	}
	if in.AssignedTo != nil {
		_, err = c.Exec(ctx, `UPDATE tests SET status = ?, updated_at = ?, assigned_to = ? WHERE id = ?`, in.Status, t, nz(in.AssignedTo), testID)
	} else {
		_, err = c.Exec(ctx, `UPDATE tests SET status = ?, updated_at = ? WHERE id = ?`, in.Status, t, testID)
	}
	return id, err
}

func (s *Server) addResult(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.loadTest(r.Context(), id)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), t.RunID)
	if err != nil {
		return err
	}
	if run.IsCompleted {
		return badRequest("run is closed; results can no longer be added")
	}
	var in resultInput
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := in.validate(); err != nil {
		return err
	}
	var rid int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		rid, err = insertResult(r.Context(), c, id, in, currentUser(r).ID)
		return err
	})
	if err != nil {
		return err
	}
	res, err := s.queryResults(r.Context(), "x.id = ?", rid)
	if err != nil {
		return err
	}
	writeJSON(w, 201, res[0])
	return nil
}

// addResultsByCase records many results in one call, keyed by case id. This is the
// endpoint CI pipelines and test frameworks use.
func (s *Server) addResultsByCase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	if run.IsCompleted {
		return badRequest("run is closed; results can no longer be added")
	}
	var in struct {
		Results    []resultInput `json:"results"`
		AddMissing bool          `json:"add_missing"` // add cases that are not in the run yet
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if len(in.Results) == 0 {
		return badRequest("results is empty")
	}
	if len(in.Results) > 5000 {
		return badRequest("too many results in one request (max 5000)")
	}
	for i, x := range in.Results {
		if x.CaseID <= 0 {
			return badRequest(fmt.Sprintf("results[%d].case_id is required", i))
		}
		if err := x.validate(); err != nil {
			return badRequest(fmt.Sprintf("results[%d]: %s", i, err.Error()))
		}
	}
	created := []int64{}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		rows, err := c.Query(r.Context(), `SELECT id, case_id FROM tests WHERE run_id = ?`, id)
		if err != nil {
			return err
		}
		byCase := map[int64]int64{}
		for rows.Next() {
			var tid, cid int64
			if err := rows.Scan(&tid, &cid); err != nil {
				rows.Close()
				return err
			}
			byCase[cid] = tid
		}
		rows.Close()
		for i, x := range in.Results {
			tid, ok := byCase[x.CaseID]
			if !ok {
				if !in.AddMissing {
					return badRequest(fmt.Sprintf("results[%d]: case C%d is not in this run (set add_missing to add it)", i, x.CaseID))
				}
				var n int
				if err := c.QueryRow(r.Context(), `SELECT COUNT(*) FROM test_cases WHERE id = ? AND project_id = ? AND is_deleted = ?`,
					x.CaseID, run.ProjectID, false).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					return badRequest(fmt.Sprintf("results[%d]: case C%d not found in this project", i, x.CaseID))
				}
				if err := addTests(r.Context(), c, id, []int64{x.CaseID}, run.AssignedTo); err != nil {
					return err
				}
				if err := c.QueryRow(r.Context(), `SELECT id FROM tests WHERE run_id = ? AND case_id = ?`, id, x.CaseID).Scan(&tid); err != nil {
					return err
				}
				byCase[x.CaseID] = tid
			}
			rid, err := insertResult(r.Context(), c, tid, x, currentUser(r).ID)
			if err != nil {
				return err
			}
			created = append(created, rid)
		}
		return nil
	})
	if err != nil {
		return err
	}
	res := []Result{}
	for _, chunk := range db.Chunks(created, db.MaxInList) {
		in, args := db.In(chunk)
		part, err := s.queryResults(r.Context(), "x.id IN "+in, args...)
		if err != nil {
			return err
		}
		res = append(res, part...)
	}
	writeJSON(w, 201, res)
	return nil
}

// exportRunCSV streams a run's tests with their latest result as CSV.
func (s *Server) exportRunCSV(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), id)
	if err != nil {
		return err
	}
	rows, err := s.db.Query(r.Context(), `SELECT t.id, t.case_id, c.title, s.name, c.priority, c.case_type, c.refs, t.status, u.name,
		x.comment, x.defects, x.version, x.elapsed, xu.name, x.created_at, t.case_snapshot
		FROM tests t
		JOIN test_cases c ON c.id = t.case_id
		LEFT JOIN sections s ON s.id = c.section_id
		LEFT JOIN users u ON u.id = t.assigned_to
		LEFT JOIN results x ON x.id = (SELECT MAX(x2.id) FROM results x2 WHERE x2.test_id = t.id)
		LEFT JOIN users xu ON xu.id = x.created_by
		WHERE t.run_id = ? ORDER BY s.sort_order, c.section_id, c.id`, id)
	if err != nil {
		return err
	}
	defer rows.Close()

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="run-R%d.csv"`, run.ID))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"Test ID", "Case ID", "Title", "Section", "Priority", "Type", "References", "Status", "Assigned To",
		"Comment", "Defects", "Version", "Elapsed", "Tested By", "Tested At"})
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	for rows.Next() {
		var tid, cid int64
		var title, prio, typ, refs, status string
		var section, assignee, comment, defects, version, elapsed, testedBy *string
		var testedAt *time.Time
		var snap *string
		if err := rows.Scan(&tid, &cid, &title, &section, &prio, &typ, &refs, &status, &assignee,
			&comment, &defects, &version, &elapsed, &testedBy, &testedAt, &snap); err != nil {
			return err
		}
		if snap != nil {
			var cs caseSnapshot
			if json.Unmarshal([]byte(*snap), &cs) == nil {
				title, section, prio, typ, refs = cs.Title, cs.SectionName, cs.Priority, cs.Type, cs.Refs
			}
		}
		at := ""
		if testedAt != nil {
			at = testedAt.UTC().Format(time.RFC3339)
		}
		_ = cw.Write([]string{"T" + itoa(tid), "C" + itoa(cid), csvSafe(title), csvSafe(str(section)), prio, typ, csvSafe(refs), status,
			str(assignee), csvSafe(str(comment)), csvSafe(str(defects)), csvSafe(str(version)), str(elapsed), str(testedBy), at})
	}
	cw.Flush()
	return rows.Err()
}

// csvSafe stops spreadsheet apps from treating cell text as a formula.
func csvSafe(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
