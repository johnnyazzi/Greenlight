package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// ---- sections ----

type Section struct {
	ID          int64     `json:"id"`
	ProjectID   int64     `json:"project_id"`
	ParentID    *int64    `json:"parent_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	SortOrder   int       `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
}

func (s *Server) loadSection(ctx context.Context, id int64) (Section, error) {
	var x Section
	err := s.db.QueryRow(ctx, `SELECT id, project_id, parent_id, name, description, sort_order, created_at FROM sections WHERE id = ?`, id).
		Scan(&x.ID, &x.ProjectID, &x.ParentID, &x.Name, &x.Description, &x.SortOrder, &x.CreatedAt)
	if err != nil {
		return x, err
	}
	return x, s.checkAccess(ctx, x.ProjectID)
}

func (s *Server) listSections(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	rows, err := s.db.Query(r.Context(), `SELECT id, project_id, parent_id, name, description, sort_order, created_at
		FROM sections WHERE project_id = ? ORDER BY sort_order, name`, pid)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Section{}
	for rows.Next() {
		var x Section
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.ParentID, &x.Name, &x.Description, &x.SortOrder, &x.CreatedAt); err != nil {
			return err
		}
		out = append(out, x)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) checkParentSection(ctx context.Context, projectID int64, parentID *int64, selfID int64) error {
	if parentID == nil {
		return nil
	}
	// Walk up from the proposed parent to make sure it is in this project and not a descendant of self.
	cur := *parentID
	for i := 0; i < 100; i++ {
		p, err := s.loadSection(ctx, cur)
		if err != nil || p.ProjectID != projectID {
			return badRequest("parent section not found in this project")
		}
		if p.ID == selfID {
			return badRequest("a section cannot be moved inside itself")
		}
		if p.ParentID == nil {
			return nil
		}
		cur = *p.ParentID
	}
	return badRequest("section nesting is too deep")
}

func (s *Server) createSection(w http.ResponseWriter, r *http.Request) error {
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
		ParentID    *int64 `json:"parent_id"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	if err := s.checkParentSection(r.Context(), pid, in.ParentID, 0); err != nil {
		return err
	}
	var order int
	if err := s.db.QueryRow(r.Context(), `SELECT COALESCE(MAX(sort_order), 0) + 1 FROM sections WHERE project_id = ?`, pid).Scan(&order); err != nil {
		return err
	}
	var id int64
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		id, err = c.InsertID(r.Context(), "sections", []string{"project_id", "parent_id", "name", "description", "sort_order", "created_at"},
			pid, in.ParentID, name, in.Description, order, now())
		if err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "section", id, "created", "Created section "+name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	sec, err := s.loadSection(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, sec)
	return nil
}

func (s *Server) updateSection(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	sec, err := s.loadSection(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		ParentID    *int64  `json:"parent_id"`
		MoveToRoot  bool    `json:"move_to_root"`
		SortOrder   *int    `json:"sort_order"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		if sec.Name, err = trimRequired("name", *in.Name, 255); err != nil {
			return err
		}
	}
	if in.Description != nil {
		sec.Description = *in.Description
	}
	if in.MoveToRoot {
		sec.ParentID = nil
	} else if in.ParentID != nil {
		if err := s.checkParentSection(r.Context(), sec.ProjectID, in.ParentID, id); err != nil {
			return err
		}
		sec.ParentID = in.ParentID
	}
	if in.SortOrder != nil {
		sec.SortOrder = *in.SortOrder
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE sections SET name = ?, description = ?, parent_id = ?, sort_order = ? WHERE id = ?`,
			sec.Name, sec.Description, sec.ParentID, sec.SortOrder, id); err != nil {
			return err
		}
		return audit(r.Context(), c, sec.ProjectID, "section", id, "updated", "Updated section "+sec.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	writeJSON(w, 200, sec)
	return nil
}

// deleteSection removes a section and its subsections. Cases inside are soft-deleted
// so that historical run results stay intact.
func (s *Server) deleteSection(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	sec, err := s.loadSection(r.Context(), id)
	if err != nil {
		return err
	}
	// Collect the subtree.
	rows, err := s.db.Query(r.Context(), `SELECT id, parent_id FROM sections WHERE project_id = ?`, sec.ProjectID)
	if err != nil {
		return err
	}
	children := map[int64][]int64{}
	for rows.Next() {
		var sid int64
		var parent *int64
		if err := rows.Scan(&sid, &parent); err != nil {
			rows.Close()
			return err
		}
		if parent != nil {
			children[*parent] = append(children[*parent], sid)
		}
	}
	rows.Close()
	subtree := []int64{id}
	for i := 0; i < len(subtree); i++ {
		subtree = append(subtree, children[subtree[i]]...)
	}
	in, args := db.In(subtree)
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE test_cases SET is_deleted = ?, section_id = NULL, updated_at = ? WHERE section_id IN `+in,
			append([]any{true, now()}, args...)...); err != nil {
			return err
		}
		if _, err := c.Exec(r.Context(), `UPDATE sections SET parent_id = NULL WHERE id IN `+in, args...); err != nil {
			return err
		}
		if _, err := c.Exec(r.Context(), `DELETE FROM sections WHERE id IN `+in, args...); err != nil {
			return err
		}
		return audit(r.Context(), c, sec.ProjectID, "section", id, "deleted", "Deleted section "+sec.Name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// ---- test cases ----

type Step struct {
	Content  string `json:"content"`
	Expected string `json:"expected"`
	// SharedStepID marks a placeholder for a shared step set (in a case's own steps)
	// or, in a flattened list, the shared set a step came from.
	SharedStepID *int64 `json:"shared_step_id,omitempty"`
	SharedTitle  string `json:"shared_title,omitempty"`
	// Shared holds the expanded steps of a placeholder (read only).
	Shared []Step `json:"shared_steps,omitempty"`
}

type Case struct {
	ID             int64     `json:"id"`
	ProjectID      int64     `json:"project_id"`
	SectionID      *int64    `json:"section_id"`
	Title          string    `json:"title"`
	Preconditions  string    `json:"preconditions"`
	Steps          []Step    `json:"steps"`
	ExpectedResult string    `json:"expected_result"`
	Priority       string    `json:"priority"`
	Type           string    `json:"type"`
	Tags           []string  `json:"tags"`
	Refs           string    `json:"refs"`
	Estimate       string    `json:"estimate"`
	IsAutomated    bool      `json:"is_automated"`
	IsDeleted      bool      `json:"is_deleted"`
	CreatedBy      *int64    `json:"created_by"`
	UpdatedBy      *int64    `json:"updated_by"`
	UpdatedByName  *string   `json:"updated_by_name"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	// CustomFields holds this project's custom field values, keyed by field key.
	CustomFields map[string]any `json:"custom_fields"`
}

var (
	Priorities = []string{"low", "medium", "high", "critical"}
	CaseTypes  = []string{"functional", "regression", "smoke", "acceptance", "integration", "performance", "security", "usability", "other"}
)

func oneOf(v string, allowed []string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

const caseSelect = `SELECT c.id, c.project_id, c.section_id, c.title, c.preconditions, c.steps, c.expected_result,
	c.priority, c.case_type, c.tags, c.refs, c.estimate, c.is_automated, c.is_deleted,
	c.created_by, c.updated_by, u.name, c.created_at, c.updated_at
	FROM test_cases c LEFT JOIN users u ON u.id = c.updated_by`

func scanCase(sc interface{ Scan(...any) error }) (Case, error) {
	var c Case
	var steps, tags string
	err := sc.Scan(&c.ID, &c.ProjectID, &c.SectionID, &c.Title, &c.Preconditions, &steps, &c.ExpectedResult,
		&c.Priority, &c.Type, &tags, &c.Refs, &c.Estimate, &c.IsAutomated, &c.IsDeleted,
		&c.CreatedBy, &c.UpdatedBy, &c.UpdatedByName, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return c, err
	}
	c.Steps = []Step{}
	_ = json.Unmarshal([]byte(steps), &c.Steps)
	c.Tags = splitTags(tags)
	return c, nil
}

func splitTags(s string) []string {
	out := []string{}
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func normalizeTags(tags []string) string {
	seen := map[string]bool{}
	var out []string
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(t, ",", " ")))
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return clip(strings.Join(out, ","), 500)
}

func (s *Server) loadCase(ctx context.Context, id int64) (Case, error) {
	c, err := scanCase(s.db.QueryRow(ctx, caseSelect+` WHERE c.id = ?`, id))
	if err != nil {
		return c, err
	}
	if err := s.checkAccess(ctx, c.ProjectID); err != nil {
		return c, err
	}
	list := []Case{c}
	err = decorateCases(ctx, s.db.Conn, list, true)
	return list[0], err
}

// decorateCases loads custom field values and, if expand is set, fills in shared steps.
func decorateCases(ctx context.Context, c db.Conn, cases []Case, expand bool) error {
	ids := make([]int64, len(cases))
	var shared []int64
	for i, x := range cases {
		ids[i] = x.ID
		shared = append(shared, sharedIDs(x.Steps)...)
	}
	custom, err := loadCustomValues(ctx, c, ids)
	if err != nil {
		return err
	}
	var m map[int64]SharedStep
	if expand && len(shared) > 0 {
		if m, err = sharedMap(ctx, c, shared); err != nil {
			return err
		}
	}
	for i := range cases {
		cases[i].CustomFields = custom[cases[i].ID]
		if cases[i].CustomFields == nil {
			cases[i].CustomFields = map[string]any{}
		}
		if expand {
			cases[i].Steps = expandSteps(cases[i].Steps, m)
		}
	}
	return nil
}

// caseSummarySelect leaves out the long text fields, for pickers and big lists.
var caseSummarySelect = strings.Replace(caseSelect, "c.preconditions, c.steps, c.expected_result", "'', '[]', ''", 1)

// caseFilter builds the WHERE clause for listing a project's cases from query parameters:
// section_id (with include_subsections=true for the whole subtree; "none" for no section),
// q, priority, type, tag and automated.
func (s *Server) caseFilter(r *http.Request, pid int64) (string, []any, error) {
	q := r.URL.Query()
	where := []string{"c.project_id = ?", "c.is_deleted = ?"}
	args := []any{pid, false}
	if v := q.Get("section_id"); v == "none" {
		where = append(where, "c.section_id IS NULL")
	} else if sid := queryInt(r, "section_id"); sid != nil {
		ids := []int64{*sid}
		if q.Get("include_subsections") == "true" {
			rows, err := s.db.Query(r.Context(), `SELECT id, parent_id FROM sections WHERE project_id = ?`, pid)
			if err != nil {
				return "", nil, err
			}
			children := map[int64][]int64{}
			for rows.Next() {
				var id int64
				var parent *int64
				if err := rows.Scan(&id, &parent); err != nil {
					rows.Close()
					return "", nil, err
				}
				if parent != nil {
					children[*parent] = append(children[*parent], id)
				}
			}
			rows.Close()
			for i := 0; i < len(ids); i++ {
				ids = append(ids, children[ids[i]]...)
			}
		}
		in, inArgs := db.In(ids)
		where = append(where, "c.section_id IN "+in)
		args = append(args, inArgs...)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = append(where, "(LOWER(c.title) LIKE ? OR LOWER(c.refs) LIKE ?)")
		like := "%" + strings.ToLower(v) + "%"
		args = append(args, like, like)
	}
	if v := q.Get("priority"); v != "" {
		where = append(where, "c.priority = ?")
		args = append(args, v)
	}
	if v := q.Get("type"); v != "" {
		where = append(where, "c.case_type = ?")
		args = append(args, v)
	}
	if v := strings.ToLower(strings.TrimSpace(q.Get("tag"))); v != "" {
		where = append(where, "CONCAT(',', c.tags, ',') LIKE ?")
		args = append(args, "%,"+v+",%")
	}
	if v := q.Get("automated"); v == "true" || v == "false" {
		where = append(where, "c.is_automated = ?")
		args = append(args, v == "true")
	}
	for k := range q {
		if strings.HasPrefix(k, "cf_") {
			fields, err := projectFields(r.Context(), s.db.Conn, pid)
			if err != nil {
				return "", nil, err
			}
			cw, ca, err := customFilter(fields, q)
			if err != nil {
				return "", nil, err
			}
			where = append(where, cw...)
			args = append(args, ca...)
			break
		}
	}
	return strings.Join(where, " AND "), args, nil
}

// listCases lists a project's cases. Paging: limit (1-1000) and offset; with a limit the
// total number of matches is sent in the X-Total-Count header. summary=true leaves out
// preconditions, steps and expected result.
func (s *Server) listCases(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	where, args, err := s.caseFilter(r, pid)
	if err != nil {
		return err
	}
	summary := r.URL.Query().Get("summary") == "true"
	sel := caseSelect
	if summary {
		sel = caseSummarySelect
	}
	query := sel + ` WHERE ` + where + ` ORDER BY c.section_id, c.id`
	if limit := queryInt(r, "limit"); limit != nil {
		if *limit < 1 || *limit > 1000 {
			return badRequest("limit must be between 1 and 1000")
		}
		offset := int64(0)
		if o := queryInt(r, "offset"); o != nil && *o > 0 {
			offset = *o
		}
		var total int
		if err := s.db.QueryRow(r.Context(), `SELECT COUNT(*) FROM test_cases c WHERE `+where, args...).Scan(&total); err != nil {
			return err
		}
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		query += ` OFFSET ? ROWS FETCH NEXT ? ROWS ONLY`
		args = append(args, offset, *limit)
	}
	rows, err := s.db.Query(r.Context(), query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Case{}
	for rows.Next() {
		c, err := scanCase(rows)
		if err != nil {
			return err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := decorateCases(r.Context(), s.db.Conn, out, !summary); err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) getCase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	c, err := s.loadCase(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, c)
	return nil
}

type caseInput struct {
	SectionID      *int64    `json:"section_id"`
	Title          *string   `json:"title"`
	Preconditions  *string   `json:"preconditions"`
	Steps          *[]Step   `json:"steps"`
	ExpectedResult *string   `json:"expected_result"`
	Priority       *string   `json:"priority"`
	Type           *string   `json:"type"`
	Tags           *[]string `json:"tags"`
	Refs           *string   `json:"refs"`
	Estimate       *string   `json:"estimate"`
	IsAutomated    *bool     `json:"is_automated"`
	// CustomFields sets values by field key; keys not sent are left unchanged, null clears.
	CustomFields map[string]json.RawMessage `json:"custom_fields"`
}

// applyCaseInput copies set fields from in onto c and validates the result. It returns
// the custom field values to write (field id -> values).
func (s *Server) applyCaseInput(ctx context.Context, c *Case, in caseInput, creating bool) (map[int64][]string, error) {
	if c.CustomFields == nil {
		c.CustomFields = map[string]any{}
	}
	var custom map[int64][]string
	if len(in.CustomFields) > 0 || creating {
		fields, err := projectFields(ctx, s.db.Conn, c.ProjectID)
		if err != nil {
			return nil, err
		}
		if custom, err = customInput(fields, in.CustomFields, c.CustomFields, creating); err != nil {
			return nil, err
		}
	}
	return custom, s.applyCaseCore(ctx, c, in)
}

func (s *Server) applyCaseCore(ctx context.Context, c *Case, in caseInput) error {
	if in.SectionID != nil {
		if *in.SectionID == 0 {
			c.SectionID = nil
		} else {
			sec, err := s.loadSection(ctx, *in.SectionID)
			if err != nil || sec.ProjectID != c.ProjectID {
				return badRequest("section not found in this project")
			}
			c.SectionID = in.SectionID
		}
	}
	if in.Title != nil {
		c.Title = strings.TrimSpace(*in.Title)
	}
	if c.Title == "" {
		return badRequest("title is required")
	}
	if len(c.Title) > 500 {
		return badRequest("title is too long")
	}
	if in.Preconditions != nil {
		c.Preconditions = *in.Preconditions
	}
	if in.Steps != nil {
		c.Steps = []Step{}
		for _, st := range *in.Steps {
			if st.SharedStepID != nil || strings.TrimSpace(st.Content) != "" || strings.TrimSpace(st.Expected) != "" {
				c.Steps = append(c.Steps, st)
			}
		}
		if len(c.Steps) > 500 {
			return badRequest("a case can have at most 500 steps")
		}
		// Shared step placeholders must point at this project's shared steps.
		if ids := sharedIDs(c.Steps); len(ids) > 0 {
			m, err := sharedMap(ctx, s.db.Conn, ids)
			if err != nil {
				return err
			}
			for _, id := range ids {
				if sh, ok := m[id]; !ok || sh.ProjectID != c.ProjectID {
					return badRequest(fmt.Sprintf("shared steps %d not found in this project", id))
				}
			}
			c.Steps = expandSteps(storageSteps(c.Steps), m)
		}
	}
	if in.ExpectedResult != nil {
		c.ExpectedResult = *in.ExpectedResult
	}
	if in.Priority != nil {
		c.Priority = *in.Priority
	}
	if !oneOf(c.Priority, Priorities) {
		return badRequest("priority must be one of " + strings.Join(Priorities, ", "))
	}
	if in.Type != nil {
		c.Type = *in.Type
	}
	if !oneOf(c.Type, CaseTypes) {
		return badRequest("type must be one of " + strings.Join(CaseTypes, ", "))
	}
	if in.Tags != nil {
		c.Tags = splitTags(normalizeTags(*in.Tags))
	}
	if in.Refs != nil {
		c.Refs = clip(*in.Refs, 500)
	}
	if in.Estimate != nil {
		c.Estimate = clip(*in.Estimate, 50)
	}
	if in.IsAutomated != nil {
		c.IsAutomated = *in.IsAutomated
	}
	return nil
}

func (s *Server) createCase(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in caseInput
	if err := decode(r, &in); err != nil {
		return err
	}
	c := Case{ProjectID: pid, Priority: "medium", Type: "functional", Steps: []Step{}, Tags: []string{}}
	custom, err := s.applyCaseInput(r.Context(), &c, in, true)
	if err != nil {
		return err
	}
	u := currentUser(r)
	steps, _ := json.Marshal(storageSteps(c.Steps))
	t := now()
	var id int64
	err = s.db.Tx(r.Context(), func(tx db.Conn) error {
		var err error
		id, err = tx.InsertID(r.Context(), "test_cases",
			[]string{"project_id", "section_id", "title", "preconditions", "steps", "expected_result", "priority", "case_type",
				"tags", "refs", "estimate", "is_automated", "is_deleted", "created_by", "updated_by", "created_at", "updated_at"},
			pid, c.SectionID, c.Title, c.Preconditions, string(steps), c.ExpectedResult, c.Priority, c.Type,
			normalizeTags(c.Tags), c.Refs, c.Estimate, c.IsAutomated, false, u.ID, u.ID, t, t)
		if err != nil {
			return err
		}
		if err := writeCustomValues(r.Context(), tx, id, custom); err != nil {
			return err
		}
		if err := syncCaseShared(r.Context(), tx, id, c.Steps); err != nil {
			return err
		}
		return audit(r.Context(), tx, pid, "case", id, "created", "Created case C"+itoa(id)+": "+c.Title, nil, u.ID)
	})
	if err != nil {
		return err
	}
	c, err = s.loadCase(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, c)
	return nil
}

func (s *Server) updateCase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	before, err := s.loadCase(r.Context(), id)
	if err != nil {
		return err
	}
	if before.IsDeleted {
		return httpError{404, "not found"}
	}
	var in caseInput
	if err := decode(r, &in); err != nil {
		return err
	}
	c := before
	c.Steps = append([]Step{}, before.Steps...)
	c.CustomFields = map[string]any{}
	for k, v := range before.CustomFields {
		c.CustomFields[k] = v
	}
	custom, err := s.applyCaseInput(r.Context(), &c, in, false)
	if err != nil {
		return err
	}
	changes := diffCase(before, c)
	if len(changes) == 0 {
		writeJSON(w, 200, before)
		return nil
	}
	u := currentUser(r)
	steps, _ := json.Marshal(storageSteps(c.Steps))
	err = s.db.Tx(r.Context(), func(tx db.Conn) error {
		_, err := tx.Exec(r.Context(), `UPDATE test_cases SET section_id = ?, title = ?, preconditions = ?, steps = ?,
			expected_result = ?, priority = ?, case_type = ?, tags = ?, refs = ?, estimate = ?, is_automated = ?,
			updated_by = ?, updated_at = ? WHERE id = ?`,
			c.SectionID, c.Title, c.Preconditions, string(steps), c.ExpectedResult, c.Priority, c.Type,
			normalizeTags(c.Tags), c.Refs, c.Estimate, c.IsAutomated, u.ID, now(), id)
		if err != nil {
			return err
		}
		if err := writeCustomValues(r.Context(), tx, id, custom); err != nil {
			return err
		}
		if err := syncCaseShared(r.Context(), tx, id, c.Steps); err != nil {
			return err
		}
		return audit(r.Context(), tx, c.ProjectID, "case", id, "updated", "Updated case C"+itoa(id)+": "+c.Title, changes, u.ID)
	})
	if err != nil {
		return err
	}
	c, err = s.loadCase(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, c)
	return nil
}

type change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

func diffCase(a, b Case) map[string]change {
	out := map[string]change{}
	add := func(name string, x, y any) {
		if !reflect.DeepEqual(x, y) {
			out[name] = change{x, y}
		}
	}
	add("section_id", a.SectionID, b.SectionID)
	add("title", a.Title, b.Title)
	add("preconditions", a.Preconditions, b.Preconditions)
	add("steps", storageSteps(a.Steps), storageSteps(b.Steps))
	add("expected_result", a.ExpectedResult, b.ExpectedResult)
	add("priority", a.Priority, b.Priority)
	add("type", a.Type, b.Type)
	add("tags", a.Tags, b.Tags)
	add("refs", a.Refs, b.Refs)
	add("estimate", a.Estimate, b.Estimate)
	add("is_automated", a.IsAutomated, b.IsAutomated)
	for k := range a.CustomFields {
		add("custom."+k, a.CustomFields[k], b.CustomFields[k])
	}
	for k := range b.CustomFields {
		if _, ok := a.CustomFields[k]; !ok {
			add("custom."+k, nil, b.CustomFields[k])
		}
	}
	return out
}

func (s *Server) deleteCase(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	c, err := s.loadCase(r.Context(), id)
	if err != nil {
		return err
	}
	u := currentUser(r)
	err = s.db.Tx(r.Context(), func(tx db.Conn) error {
		if _, err := tx.Exec(r.Context(), `UPDATE test_cases SET is_deleted = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
			true, u.ID, now(), id); err != nil {
			return err
		}
		// Remove the case from runs that are still open and have no results for it yet.
		if _, err := tx.Exec(r.Context(), `DELETE FROM tests WHERE case_id = ? AND status = ?
			AND run_id IN (SELECT id FROM test_runs WHERE is_completed = ?)`, id, StatusUntested, false); err != nil {
			return err
		}
		return audit(r.Context(), tx, c.ProjectID, "case", id, "deleted", "Deleted case C"+itoa(id)+": "+c.Title, nil, u.ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (s *Server) caseHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadCase(r.Context(), id); err != nil {
		return err
	}
	out, err := s.queryAudit(r.Context(), "a.entity_type = ? AND a.entity_id = ?", 200, "case", id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

// caseResults lists every result recorded for a case, across all runs.
func (s *Server) caseResults(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadCase(r.Context(), id); err != nil {
		return err
	}
	out, err := s.queryResults(r.Context(), "t.case_id = ?", id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}
