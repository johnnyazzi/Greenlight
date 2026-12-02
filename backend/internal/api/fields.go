package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// Custom fields: each project defines extra fields for its test cases.
// Values live in case_field_values, one row per value (multi-select has several),
// and appear on a case as "custom_fields": {"<key>": value}.

type CustomField struct {
	ID          int64     `json:"id"`
	ProjectID   int64     `json:"project_id"`
	Name        string    `json:"name"`
	Key         string    `json:"key"`
	Type        string    `json:"type"`
	Description string    `json:"description"`
	Options     []string  `json:"options"`
	IsRequired  bool      `json:"is_required"`
	SortOrder   int       `json:"sort_order"`
	CreatedAt   time.Time `json:"created_at"`
}

var FieldTypes = []string{"text", "long_text", "number", "checkbox", "date", "dropdown", "multi_select", "url"}

func (f CustomField) hasOptions() bool { return f.Type == "dropdown" || f.Type == "multi_select" }

const fieldSelect = `SELECT id, project_id, name, field_key, field_type, description, options, is_required, sort_order, created_at FROM custom_fields`

func scanField(sc interface{ Scan(...any) error }) (CustomField, error) {
	var f CustomField
	var opts string
	err := sc.Scan(&f.ID, &f.ProjectID, &f.Name, &f.Key, &f.Type, &f.Description, &opts, &f.IsRequired, &f.SortOrder, &f.CreatedAt)
	f.Options = []string{}
	_ = json.Unmarshal([]byte(opts), &f.Options)
	return f, err
}

func projectFields(ctx context.Context, c db.Conn, pid int64) ([]CustomField, error) {
	rows, err := c.Query(ctx, fieldSelect+` WHERE project_id = ? ORDER BY sort_order, id`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CustomField{}
	for rows.Next() {
		f, err := scanField(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Server) loadField(ctx context.Context, id int64) (CustomField, error) {
	f, err := scanField(s.db.QueryRow(ctx, fieldSelect+` WHERE id = ?`, id))
	if err != nil {
		return f, err
	}
	return f, s.checkAccess(ctx, f.ProjectID)
}

func (s *Server) listFields(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	out, err := projectFields(r.Context(), s.db.Conn, pid)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

var keyChars = regexp.MustCompile(`[^a-z0-9]+`)

// fieldKey makes a stable machine name from a field name, e.g. "Browser / OS" -> "browser_os".
func fieldKey(name string, taken map[string]bool) string {
	k := strings.Trim(keyChars.ReplaceAllString(strings.ToLower(name), "_"), "_")
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		k = "f_" + k
	}
	if len(k) > 50 {
		k = strings.TrimRight(k[:50], "_")
	}
	base := k
	for i := 2; taken[k]; i++ {
		k = base + "_" + strconv.Itoa(i)
	}
	return k
}

func cleanOptions(opts []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, o := range opts {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if len(o) > 200 {
			return nil, badRequest("options must be 200 characters or fewer")
		}
		if seen[strings.ToLower(o)] {
			return nil, badRequest("option " + strconv.Quote(o) + " is listed twice")
		}
		seen[strings.ToLower(o)] = true
		out = append(out, o)
	}
	if len(out) == 0 {
		return nil, badRequest("dropdown and multi-select fields need at least one option")
	}
	if len(out) > 200 {
		return nil, badRequest("a field can have at most 200 options")
	}
	return out, nil
}

func (s *Server) createField(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	var in struct {
		Name        string   `json:"name"`
		Type        string   `json:"type"`
		Description string   `json:"description"`
		Options     []string `json:"options"`
		IsRequired  bool     `json:"is_required"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	f := CustomField{ProjectID: pid, Type: in.Type, Description: in.Description, IsRequired: in.IsRequired, Options: []string{}}
	if f.Name, err = trimRequired("name", in.Name, 100); err != nil {
		return err
	}
	if !oneOf(f.Type, FieldTypes) {
		return badRequest("type must be one of " + strings.Join(FieldTypes, ", "))
	}
	if f.hasOptions() {
		if f.Options, err = cleanOptions(in.Options); err != nil {
			return err
		}
	}
	existing, err := projectFields(r.Context(), s.db.Conn, pid)
	if err != nil {
		return err
	}
	if len(existing) >= 100 {
		return badRequest("a project can have at most 100 custom fields")
	}
	taken := map[string]bool{}
	for _, e := range existing {
		taken[e.Key] = true
		if strings.EqualFold(e.Name, f.Name) {
			return httpError{409, "a field named " + strconv.Quote(e.Name) + " already exists"}
		}
		if e.SortOrder >= f.SortOrder {
			f.SortOrder = e.SortOrder + 1
		}
	}
	f.Key = fieldKey(f.Name, taken)
	opts, _ := json.Marshal(f.Options)
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		var err error
		f.ID, err = c.InsertID(r.Context(), "custom_fields",
			[]string{"project_id", "name", "field_key", "field_type", "description", "options", "is_required", "sort_order", "created_at"},
			pid, f.Name, f.Key, f.Type, f.Description, string(opts), f.IsRequired, f.SortOrder, now())
		if err != nil {
			return err
		}
		return audit(r.Context(), c, pid, "field", f.ID, "created", "Created custom field "+f.Name, nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	f, err = s.loadField(r.Context(), f.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 201, f)
	return nil
}

// updateField changes a field's name, description, options, required flag or order.
// The key and type never change, so API clients and stored values stay valid.
func (s *Server) updateField(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	f, err := s.loadField(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Name        *string   `json:"name"`
		Description *string   `json:"description"`
		Options     *[]string `json:"options"`
		IsRequired  *bool     `json:"is_required"`
		SortOrder   *int      `json:"sort_order"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Name != nil {
		if f.Name, err = trimRequired("name", *in.Name, 100); err != nil {
			return err
		}
		others, err := projectFields(r.Context(), s.db.Conn, f.ProjectID)
		if err != nil {
			return err
		}
		for _, o := range others {
			if o.ID != f.ID && strings.EqualFold(o.Name, f.Name) {
				return httpError{409, "a field named " + strconv.Quote(o.Name) + " already exists"}
			}
		}
	}
	if in.Description != nil {
		f.Description = *in.Description
	}
	if in.Options != nil {
		if !f.hasOptions() {
			return badRequest("only dropdown and multi-select fields have options")
		}
		if f.Options, err = cleanOptions(*in.Options); err != nil {
			return err
		}
	}
	if in.IsRequired != nil {
		f.IsRequired = *in.IsRequired
	}
	if in.SortOrder != nil {
		f.SortOrder = *in.SortOrder
	}
	opts, _ := json.Marshal(f.Options)
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `UPDATE custom_fields SET name = ?, description = ?, options = ?, is_required = ?, sort_order = ? WHERE id = ?`,
			f.Name, f.Description, string(opts), f.IsRequired, f.SortOrder, id); err != nil {
			return err
		}
		return audit(r.Context(), c, f.ProjectID, "field", id, "updated", "Updated custom field "+f.Name, in, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	writeJSON(w, 200, f)
	return nil
}

func (s *Server) deleteField(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	f, err := s.loadField(r.Context(), id)
	if err != nil {
		return err
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `DELETE FROM case_field_values WHERE field_id = ?`, id); err != nil {
			return err
		}
		if _, err := c.Exec(r.Context(), `DELETE FROM custom_fields WHERE id = ?`, id); err != nil {
			return err
		}
		return audit(r.Context(), c, f.ProjectID, "field", id, "deleted", "Deleted custom field "+f.Name+" and its values", nil, currentUser(r).ID)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// ---- values ----

// parseFieldValue validates a JSON value for a field and returns the strings to store.
// JSON null (or an empty string / list) means "no value".
func parseFieldValue(f CustomField, raw json.RawMessage) ([]string, error) {
	bad := func(msg string) error { return badRequest(f.Name + ": " + msg) }
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var str string
	isStr := json.Unmarshal(raw, &str) == nil
	switch f.Type {
	case "text", "long_text", "url":
		if !isStr {
			return nil, bad("must be text")
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return nil, nil
		}
		max := 1000
		if f.Type == "long_text" {
			max = 20000
		}
		if len(str) > max {
			return nil, bad(fmt.Sprintf("must be %d characters or fewer", max))
		}
		if f.Type == "url" && !strings.HasPrefix(str, "http://") && !strings.HasPrefix(str, "https://") {
			return nil, bad("must be a link starting with http:// or https://")
		}
		return []string{str}, nil
	case "number":
		var n float64
		if isStr {
			if strings.TrimSpace(str) == "" {
				return nil, nil
			}
			v, err := strconv.ParseFloat(strings.TrimSpace(str), 64)
			if err != nil {
				return nil, bad("must be a number")
			}
			n = v
		} else if err := json.Unmarshal(raw, &n); err != nil {
			return nil, bad("must be a number")
		}
		return []string{strconv.FormatFloat(n, 'f', -1, 64)}, nil
	case "checkbox":
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, bad("must be true or false")
		}
		return []string{strconv.FormatBool(b)}, nil
	case "date":
		if !isStr {
			return nil, bad("must be a date like 2026-12-31")
		}
		if strings.TrimSpace(str) == "" {
			return nil, nil
		}
		t, err := parseDate(str)
		if err != nil {
			return nil, bad("must be a date like 2026-12-31")
		}
		return []string{t.Format("2006-01-02")}, nil
	case "dropdown":
		if !isStr {
			return nil, bad("must be one of the field's options")
		}
		if strings.TrimSpace(str) == "" {
			return nil, nil
		}
		opt, ok := matchOption(f, str)
		if !ok {
			return nil, bad(strconv.Quote(str) + " is not one of the options (" + strings.Join(f.Options, ", ") + ")")
		}
		return []string{opt}, nil
	case "multi_select":
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, bad("must be a list of options")
		}
		seen := map[string]bool{}
		var out []string
		for _, v := range list {
			if strings.TrimSpace(v) == "" {
				continue
			}
			opt, ok := matchOption(f, v)
			if !ok {
				return nil, bad(strconv.Quote(v) + " is not one of the options (" + strings.Join(f.Options, ", ") + ")")
			}
			if !seen[opt] {
				seen[opt] = true
				out = append(out, opt)
			}
		}
		return out, nil
	}
	return nil, bad("unknown field type")
}

func matchOption(f CustomField, v string) (string, bool) {
	v = strings.TrimSpace(v)
	for _, o := range f.Options {
		if strings.EqualFold(o, v) {
			return o, true
		}
	}
	return "", false
}

// decodeFieldValue turns stored strings back into the field's JSON value.
func decodeFieldValue(typ string, vals []string) any {
	switch typ {
	case "multi_select":
		return vals
	case "number":
		n, err := strconv.ParseFloat(vals[0], 64)
		if err != nil {
			return vals[0]
		}
		return n
	case "checkbox":
		return vals[0] == "true"
	}
	return vals[0]
}

// loadCustomValues returns each case's custom values keyed by field key.
func loadCustomValues(ctx context.Context, c db.Conn, caseIDs []int64) (map[int64]map[string]any, error) {
	type acc struct {
		typ  string
		vals []string
	}
	raw := map[int64]map[string]*acc{}
	for _, chunk := range db.Chunks(caseIDs, db.MaxInList) {
		in, args := db.In(chunk)
		rows, err := c.Query(ctx, `SELECT v.case_id, f.field_key, f.field_type, v.value FROM case_field_values v
			JOIN custom_fields f ON f.id = v.field_id WHERE v.case_id IN `+in+` ORDER BY v.id`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var cid int64
			var key, typ, val string
			if err := rows.Scan(&cid, &key, &typ, &val); err != nil {
				rows.Close()
				return nil, err
			}
			if raw[cid] == nil {
				raw[cid] = map[string]*acc{}
			}
			if raw[cid][key] == nil {
				raw[cid][key] = &acc{typ: typ}
			}
			raw[cid][key].vals = append(raw[cid][key].vals, val)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	out := map[int64]map[string]any{}
	for cid, m := range raw {
		out[cid] = map[string]any{}
		for k, a := range m {
			out[cid][k] = decodeFieldValue(a.typ, a.vals)
		}
	}
	return out, nil
}

// customInput validates submitted custom values. It returns field id -> values to store
// (nil = clear) for the keys that were sent, and applies them to current (by key).
// When creating, every required field must have a value; when updating, a required
// field cannot be cleared.
func customInput(fields []CustomField, in map[string]json.RawMessage, current map[string]any, creating bool) (map[int64][]string, error) {
	byKey := map[string]CustomField{}
	for _, f := range fields {
		byKey[f.Key] = f
	}
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[int64][]string{}
	for _, k := range keys {
		f, ok := byKey[k]
		if !ok {
			return nil, badRequest("unknown custom field " + strconv.Quote(k))
		}
		vals, err := parseFieldValue(f, in[k])
		if err != nil {
			return nil, err
		}
		out[f.ID] = vals
		if len(vals) == 0 {
			delete(current, k)
		} else {
			current[k] = decodeFieldValue(f.Type, vals)
		}
	}
	for _, f := range fields {
		if !f.IsRequired {
			continue
		}
		_, has := current[f.Key]
		_, sent := in[f.Key]
		if !has && (creating || sent) {
			return nil, badRequest(f.Name + " is required")
		}
	}
	return out, nil
}

func writeCustomValues(ctx context.Context, c db.Conn, caseID int64, vals map[int64][]string) error {
	for fid, list := range vals {
		if _, err := c.Exec(ctx, `DELETE FROM case_field_values WHERE case_id = ? AND field_id = ?`, caseID, fid); err != nil {
			return err
		}
		for _, v := range list {
			if _, err := c.Exec(ctx, `INSERT INTO case_field_values (case_id, field_id, value) VALUES (?, ?, ?)`, caseID, fid, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// customFilter adds "cf_<key>=value" query filters for a project's fields.
func customFilter(fields []CustomField, q map[string][]string) (where []string, args []any, err error) {
	for _, f := range fields {
		v := ""
		if vs, ok := q["cf_"+f.Key]; ok && len(vs) > 0 {
			v = strings.TrimSpace(vs[0])
		}
		if v == "" {
			continue
		}
		if v == "none" { // cases with no value for this field
			where = append(where, `NOT EXISTS (SELECT 1 FROM case_field_values v WHERE v.case_id = c.id AND v.field_id = ?)`)
			args = append(args, f.ID)
			continue
		}
		raw, _ := json.Marshal(v)
		switch f.Type {
		case "checkbox":
			if v != "true" && v != "false" {
				return nil, nil, badRequest(f.Name + ": filter must be true or false")
			}
			if v == "false" { // unchecked or never set
				where = append(where, `NOT EXISTS (SELECT 1 FROM case_field_values v WHERE v.case_id = c.id AND v.field_id = ? AND v.value = ?)`)
				args = append(args, f.ID, "true")
				continue
			}
			raw = []byte("true")
		case "multi_select":
			raw, _ = json.Marshal([]string{v})
		}
		vals, perr := parseFieldValue(f, raw)
		if perr != nil {
			return nil, nil, perr
		}
		if len(vals) == 0 {
			continue
		}
		if f.Type == "text" || f.Type == "long_text" || f.Type == "url" {
			where = append(where, `EXISTS (SELECT 1 FROM case_field_values v WHERE v.case_id = c.id AND v.field_id = ? AND LOWER(v.value) LIKE ?)`)
			args = append(args, f.ID, "%"+strings.ToLower(vals[0])+"%")
			continue
		}
		where = append(where, `EXISTS (SELECT 1 FROM case_field_values v WHERE v.case_id = c.id AND v.field_id = ? AND v.value = ?)`)
		args = append(args, f.ID, vals[0])
	}
	return where, args, nil
}
