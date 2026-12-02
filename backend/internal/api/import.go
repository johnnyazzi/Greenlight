package api

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// Case import from CSV, Excel (.xlsx) or a TestRail XML export.
//
// POST /projects/{id}/cases/import (multipart):
//   file        the file to import (max 10 MB, 5000 cases)
//   section_id  optional: section that imported section paths are created under
//   dry_run     "true" to only validate and preview (nothing is written)
//
// Any row error blocks the whole import; warnings do not.

const (
	maxImportBytes = 10 << 20
	maxImportCases = 5000
)

type importCase struct {
	Row            int
	Section        []string
	Title          string
	Preconditions  string
	Steps          []Step
	ExpectedResult string
	Priority       string
	Type           string
	Tags           []string
	Refs           string
	Estimate       string
	Automated      bool
	Custom         map[int64][]string // field id -> values
}

type importIssue struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

type importPreview struct {
	Row      int    `json:"row"`
	Section  string `json:"section"`
	Title    string `json:"title"`
	Priority string `json:"priority"`
	Type     string `json:"type"`
	Steps    int    `json:"steps"`
}

type ImportReport struct {
	DryRun           bool            `json:"dry_run"`
	Format           string          `json:"format"`
	CasesFound       int             `json:"cases_found"`
	Created          int             `json:"created"`
	SectionsToCreate []string        `json:"sections_to_create"`
	SectionsCreated  int             `json:"sections_created"`
	IgnoredColumns   []string        `json:"ignored_columns"`
	Warnings         []importIssue   `json:"warnings"`
	Errors           []importIssue   `json:"errors"`
	Preview          []importPreview `json:"preview"`
}

func (rep *ImportReport) warn(row int, format string, a ...any) {
	if len(rep.Warnings) < 500 {
		rep.Warnings = append(rep.Warnings, importIssue{row, fmt.Sprintf(format, a...)})
	}
}

func (rep *ImportReport) fail(row int, format string, a ...any) {
	if len(rep.Errors) < 500 {
		rep.Errors = append(rep.Errors, importIssue{row, fmt.Sprintf(format, a...)})
	}
}

func (s *Server) importCases(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBytes+1<<20)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		return badRequest("upload failed (import files are limited to 10 MB)")
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return badRequest("file is required")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxImportBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxImportBytes {
		return badRequest("import files are limited to 10 MB")
	}
	var parent *int64
	if v := r.FormValue("section_id"); v != "" && v != "0" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return badRequest("invalid section_id")
		}
		sec, err := s.loadSection(r.Context(), id)
		if err != nil || sec.ProjectID != pid {
			return badRequest("section not found in this project")
		}
		parent = &id
	}

	rep := &ImportReport{DryRun: r.FormValue("dry_run") == "true", SectionsToCreate: []string{}, IgnoredColumns: []string{},
		Warnings: []importIssue{}, Errors: []importIssue{}, Preview: []importPreview{}}
	fields, err := projectFields(r.Context(), s.db.Conn, pid)
	if err != nil {
		return err
	}
	cases := parseImport(hdr.Filename, data, fields, rep)
	rep.CasesFound = len(cases)
	if len(cases) > maxImportCases {
		rep.fail(0, "the file has %d cases; the limit is %d per import", len(cases), maxImportCases)
	}
	if len(cases) == 0 && len(rep.Errors) == 0 {
		rep.fail(0, "no test cases found in the file")
	}
	for _, c := range cases {
		if len(rep.Preview) >= 100 {
			break
		}
		rep.Preview = append(rep.Preview, importPreview{c.Row, strings.Join(c.Section, " > "), c.Title, c.Priority, c.Type, len(c.Steps)})
	}

	if rep.DryRun || len(rep.Errors) > 0 {
		// Work out which sections would be created, without writing anything.
		res, err := s.newSectionResolver(r.Context(), s.db.Conn, pid, parent, true)
		if err != nil {
			return err
		}
		for _, c := range cases {
			if _, err := res.resolve(c.Section); err != nil {
				return err
			}
		}
		rep.SectionsToCreate = res.created
		status := 200
		if !rep.DryRun {
			status = 422
		}
		writeJSON(w, status, rep)
		return nil
	}

	u := currentUser(r)
	err = s.db.Tx(r.Context(), func(tx db.Conn) error {
		res, err := s.newSectionResolver(r.Context(), tx, pid, parent, false)
		if err != nil {
			return err
		}
		t := now()
		for _, c := range cases {
			sid, err := res.resolve(c.Section)
			if err != nil {
				return err
			}
			steps, _ := json.Marshal(c.Steps)
			id, err := tx.InsertID(r.Context(), "test_cases",
				[]string{"project_id", "section_id", "title", "preconditions", "steps", "expected_result", "priority", "case_type",
					"tags", "refs", "estimate", "is_automated", "is_deleted", "created_by", "updated_by", "created_at", "updated_at"},
				pid, sid, c.Title, c.Preconditions, string(steps), c.ExpectedResult, c.Priority, c.Type,
				normalizeTags(c.Tags), clip(c.Refs, 500), clip(c.Estimate, 50), c.Automated, false, u.ID, u.ID, t, t)
			if err != nil {
				return err
			}
			if err := writeCustomValues(r.Context(), tx, id, c.Custom); err != nil {
				return err
			}
			if err := audit(r.Context(), tx, pid, "case", id, "created", "Imported case C"+itoa(id)+": "+c.Title, nil, u.ID); err != nil {
				return err
			}
		}
		rep.SectionsToCreate = res.created
		rep.SectionsCreated = len(res.created)
		rep.Created = len(cases)
		return audit(r.Context(), tx, pid, "project", pid, "imported",
			fmt.Sprintf("Imported %d cases from %s", len(cases), clip(filepath.Base(hdr.Filename), 200)), nil, u.ID)
	})
	if err != nil {
		return err
	}
	writeJSON(w, 201, rep)
	return nil
}

// sectionResolver maps section paths to ids, creating missing sections on the way.
type sectionResolver struct {
	ctx     context.Context
	c       db.Conn
	pid     int64
	root    *int64
	dry     bool
	byKey   map[string]int64 // "<parent id or 0>/<lower name>"
	names   map[int64]string // id -> display path, for the report
	order   int
	fakeID  int64
	created []string
}

func (s *Server) newSectionResolver(ctx context.Context, c db.Conn, pid int64, root *int64, dry bool) (*sectionResolver, error) {
	res := &sectionResolver{ctx: ctx, c: c, pid: pid, root: root, dry: dry, byKey: map[string]int64{}, names: map[int64]string{}}
	rows, err := c.Query(ctx, `SELECT id, parent_id, name, sort_order FROM sections WHERE project_id = ?`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var parent *int64
		var name string
		var order int
		if err := rows.Scan(&id, &parent, &name, &order); err != nil {
			return nil, err
		}
		res.byKey[sectionKey(parent, name)] = id
		res.names[id] = name
		if order > res.order {
			res.order = order
		}
	}
	return res, rows.Err()
}

func sectionKey(parent *int64, name string) string {
	p := int64(0)
	if parent != nil {
		p = *parent
	}
	return strconv.FormatInt(p, 10) + "/" + strings.ToLower(strings.TrimSpace(name))
}

func (res *sectionResolver) resolve(path []string) (*int64, error) {
	cur := res.root
	var shown []string
	for _, name := range path {
		name = clip(name, 255)
		shown = append(shown, name)
		key := sectionKey(cur, name)
		id, ok := res.byKey[key]
		if !ok {
			res.order++
			if res.dry {
				res.fakeID--
				id = res.fakeID
			} else {
				var err error
				id, err = res.c.InsertID(res.ctx, "sections", []string{"project_id", "parent_id", "name", "description", "sort_order", "created_at"},
					res.pid, cur, name, "", res.order, now())
				if err != nil {
					return nil, err
				}
			}
			res.byKey[key] = id
			res.created = append(res.created, strings.Join(shown, " > "))
		}
		idCopy := id
		cur = &idCopy
	}
	return cur, nil
}

// ---- parsing ----

func parseImport(filename string, data []byte, fields []CustomField, rep *ImportReport) []importCase {
	ext := strings.ToLower(filepath.Ext(filename))
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	switch {
	case ext == ".xml" || (ext == "" && bytes.HasPrefix(trimmed, []byte("<"))):
		rep.Format = "testrail-xml"
		return checkRequired(parseTestRailXML(data, fields, rep), fields, rep)
	case ext == ".xlsx" || bytes.HasPrefix(data, []byte("PK\x03\x04")):
		rep.Format = "xlsx"
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 200 << 20, UnzipXMLSizeLimit: 100 << 20})
		if err != nil {
			rep.fail(0, "could not read the Excel file: %v", err)
			return nil
		}
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			rep.fail(0, "the Excel file has no sheets")
			return nil
		}
		rows, err := f.GetRows(sheets[0])
		if err != nil {
			rep.fail(0, "could not read the first sheet: %v", err)
			return nil
		}
		if len(sheets) > 1 {
			rep.warn(0, "only the first sheet (%q) was read", sheets[0])
		}
		return checkRequired(parseTable(rows, fields, rep), fields, rep)
	case ext == ".xls":
		rep.fail(0, "old .xls files are not supported; save the sheet as .xlsx or CSV")
		return nil
	default:
		rep.Format = "csv"
		if !utf8.Valid(data) {
			rep.fail(0, "the CSV file is not UTF-8; in Excel use \"Save As → CSV UTF-8\"")
			return nil
		}
		text := strings.TrimPrefix(string(data), "\ufeff")
		rd := csv.NewReader(strings.NewReader(text))
		rd.Comma = sniffDelimiter(text)
		rd.FieldsPerRecord = -1
		rd.LazyQuotes = true
		rows, err := rd.ReadAll()
		if err != nil {
			rep.fail(0, "could not read the CSV file: %v", err)
			return nil
		}
		return checkRequired(parseTable(rows, fields, rep), fields, rep)
	}
}

// checkRequired reports cases missing a value for a required custom field.
func checkRequired(cases []importCase, fields []CustomField, rep *ImportReport) []importCase {
	for _, c := range cases {
		for _, f := range fields {
			if f.IsRequired && len(c.Custom[f.ID]) == 0 {
				rep.fail(c.Row, "%s is required", f.Name)
			}
		}
	}
	return cases
}

// importFieldValue converts a spreadsheet cell into stored values for a custom field.
func importFieldValue(f CustomField, cell string) ([]string, error) {
	cell = strings.TrimSpace(cell)
	if cell == "" {
		return nil, nil
	}
	var raw []byte
	switch f.Type {
	case "multi_select":
		raw, _ = json.Marshal(strings.FieldsFunc(cell, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }))
	case "checkbox":
		raw, _ = json.Marshal(mapAutomated(cell))
	default:
		raw, _ = json.Marshal(cell)
	}
	vals, err := parseFieldValue(f, raw)
	if err != nil {
		var he httpError
		if ok := asHTTPError(err, &he); ok {
			return nil, fmt.Errorf("%s", he.msg)
		}
		return nil, err
	}
	return vals, nil
}

// sniffDelimiter picks comma, semicolon or tab from the header line (Excel in many
// European locales saves CSV with semicolons).
func sniffDelimiter(text string) rune {
	line := text
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		line = text[:i]
	}
	best, bestN := ',', strings.Count(line, ",")
	for _, d := range []rune{';', '\t'} {
		if n := strings.Count(line, string(d)); n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

type col int

const (
	colIgnore col = iota
	colTitle
	colSection
	colSectionPath
	colPriority
	colType
	colPreconditions
	colSteps
	colStepExpected // numbered expected results matching numbered steps
	colExpected     // overall expected result (or numbered, if steps are numbered)
	colSepStep      // TestRail "Steps (Step)": one step per row
	colSepExpected  // TestRail "Steps (Expected Result)"
	colTags
	colRefs
	colEstimate
	colAutomated
	colID
)

var headerAliases = map[string]col{
	"title": colTitle, "name": colTitle, "test case": colTitle, "testcase": colTitle, "case": colTitle, "summary": colTitle,
	"case title": colTitle, "test case title": colTitle, "test name": colTitle,
	"section": colSection, "folder": colSection, "module": colSection,
	"section hierarchy": colSectionPath, "section path": colSectionPath, "path": colSectionPath, "folder path": colSectionPath,
	"priority": colPriority,
	"type":     colType, "case type": colType, "test type": colType,
	"preconditions": colPreconditions, "precondition": colPreconditions, "preconds": colPreconditions,
	"pre-conditions": colPreconditions, "prerequisites": colPreconditions,
	"steps": colSteps, "step": colSteps, "test steps": colSteps, "actions": colSteps, "action": colSteps, "steps (text)": colSteps,
	"step expected results": colStepExpected, "step expected result": colStepExpected, "steps expected": colStepExpected,
	"expected result": colExpected, "expected results": colExpected, "expected": colExpected, "expected outcome": colExpected,
	"steps (step)":            colSepStep,
	"steps (expected result)": colSepExpected,
	"tags":                    colTags, "labels": colTags, "label": colTags, "keywords": colTags,
	"references": colRefs, "refs": colRefs, "reference": colRefs, "requirements": colRefs, "requirement": colRefs,
	"estimate": colEstimate, "estimated time": colEstimate, "duration": colEstimate,
	"automated": colAutomated, "automation": colAutomated, "automation type": colAutomated, "is automated": colAutomated,
	"automation status": colAutomated,
	"id":                colID, "case id": colID,
}

var spaces = regexp.MustCompile(`\s+`)

func normHeader(h string) string {
	return spaces.ReplaceAllString(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))), " ")
}

func parseTable(rows [][]string, fields []CustomField, rep *ImportReport) []importCase {
	h := 0
	for h < len(rows) && strings.TrimSpace(strings.Join(rows[h], "")) == "" {
		h++
	}
	if h == len(rows) {
		rep.fail(0, "the file is empty")
		return nil
	}
	cols := make([]col, len(rows[h]))
	idx := map[col]int{}
	customCols := map[int]CustomField{}
	for i, name := range rows[h] {
		if f, ok := fieldForHeader(fields, name); ok {
			customCols[i] = f
			continue
		}
		c, ok := headerAliases[normHeader(name)]
		if !ok {
			if strings.TrimSpace(name) != "" {
				rep.IgnoredColumns = append(rep.IgnoredColumns, strings.TrimSpace(name))
			}
			continue
		}
		if _, dup := idx[c]; dup {
			rep.warn(h+1, "column %q appears more than once; using the first", name)
			continue
		}
		cols[i] = c
		idx[c] = i
	}
	if _, ok := idx[colTitle]; !ok {
		rep.fail(h+1, "no Title column found (accepted names include Title, Name, Test Case)")
		return nil
	}
	separated := false
	if _, ok := idx[colSepStep]; ok {
		separated = true
	}

	var out []importCase
	for i := h + 1; i < len(rows); i++ {
		row := rows[i]
		line := i + 1
		get := func(c col) string {
			j, ok := idx[c]
			if !ok || j >= len(row) {
				return ""
			}
			return unescapeCell(strings.TrimSpace(row[j]))
		}
		title := get(colTitle)
		if title == "" {
			// Continuation row: extra steps for the case above.
			content, expected := get(colSepStep), get(colSepExpected)
			if !separated {
				content, expected = get(colSteps), get(colStepExpected)
				if expected == "" {
					expected = get(colExpected)
				}
			}
			if content == "" && expected == "" {
				if strings.TrimSpace(strings.Join(row, "")) != "" {
					rep.fail(line, "row has no title")
				}
				continue
			}
			if len(out) == 0 {
				rep.fail(line, "step row appears before any test case")
				continue
			}
			prev := &out[len(out)-1]
			prev.Steps = append(prev.Steps, Step{Content: content, Expected: expected})
			continue
		}

		c := importCase{Row: line, Title: title, Preconditions: get(colPreconditions), Refs: get(colRefs), Estimate: get(colEstimate)}
		if len(c.Title) > 500 {
			rep.fail(line, "title is longer than 500 characters")
		}
		path := get(colSectionPath)
		if path == "" {
			path = get(colSection)
		}
		c.Section = splitPath(path)
		c.Priority = mapPriority(get(colPriority), line, rep)
		c.Type = mapType(get(colType), line, rep)
		c.Automated = mapAutomated(get(colAutomated))
		c.Custom = map[int64][]string{}
		for j, f := range customCols {
			if j >= len(row) {
				continue
			}
			vals, err := importFieldValue(f, unescapeCell(row[j]))
			if err != nil {
				rep.fail(line, "%v", err)
				continue
			}
			if len(vals) > 0 {
				c.Custom[f.ID] = vals
			}
		}
		c.Tags = strings.FieldsFunc(get(colTags), func(r rune) bool { return r == ',' || r == ';' })

		if separated {
			if content, expected := get(colSepStep), get(colSepExpected); content != "" || expected != "" {
				c.Steps = append(c.Steps, Step{Content: content, Expected: expected})
			}
			c.ExpectedResult = get(colExpected)
		} else {
			c.Steps, c.ExpectedResult = buildSteps(get(colSteps), get(colStepExpected), get(colExpected))
		}
		out = append(out, c)
	}
	for i := range out {
		if out[i].Steps == nil {
			out[i].Steps = []Step{}
		}
	}
	return out
}

// unescapeCell undoes the leading apostrophe that spreadsheet-safe exports add in
// front of cells starting with a formula character.
func unescapeCell(v string) string {
	if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
		return v[1:]
	}
	return v
}

func splitPath(p string) []string {
	var out []string
	for _, part := range strings.Split(p, ">") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

var numbered = regexp.MustCompile(`(?m)^[ \t]*(\d{1,3})[.)](?:[ \t]+|$)`)

// splitNumbered splits "1. a\n2. b" into ["a", "b"]. ok is false if text is not numbered.
func splitNumbered(text string) (parts []string, ok bool) {
	text = strings.TrimSpace(text)
	locs := numbered.FindAllStringIndex(text, -1)
	if len(locs) == 0 || locs[0][0] != 0 {
		return nil, false
	}
	for i, l := range locs {
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		parts = append(parts, strings.TrimSpace(text[l[1]:end]))
	}
	return parts, true
}

// buildSteps turns spreadsheet cells into steps. Numbered steps are split one per item
// and matched with numbered expected results; otherwise the whole cell is one step.
func buildSteps(steps, stepExpected, expected string) ([]Step, string) {
	if steps == "" {
		return []Step{}, expected
	}
	actions, ok := splitNumbered(steps)
	if !ok {
		return []Step{{Content: steps, Expected: stepExpected}}, expected
	}
	exp, expOK := splitNumbered(stepExpected)
	overall := expected
	if !expOK && stepExpected == "" {
		// A numbered "Expected Result" column next to numbered steps is per step.
		if e, ok := splitNumbered(expected); ok {
			exp, expOK, overall = e, true, ""
		}
	}
	out := make([]Step, len(actions))
	for i, a := range actions {
		out[i].Content = a
		if expOK && i < len(exp) {
			out[i].Expected = exp[i]
		}
	}
	if expOK && len(exp) > len(actions) { // keep extra expected results rather than drop them
		for _, e := range exp[len(actions):] {
			out = append(out, Step{Expected: e})
		}
	}
	return out, overall
}

func mapPriority(v string, row int, rep *ImportReport) string {
	p := strings.ToLower(strings.TrimSpace(v))
	switch {
	case p == "":
		return "medium"
	case oneOf(p, Priorities):
		return p
	case p == "4" || strings.Contains(p, "critical") || strings.Contains(p, "blocker") || strings.Contains(p, "highest") || strings.Contains(p, "urgent") || p == "p0":
		return "critical"
	case p == "3" || strings.Contains(p, "high") || strings.Contains(p, "major") || p == "p1":
		return "high"
	case p == "2" || strings.Contains(p, "medium") || strings.Contains(p, "normal") || strings.Contains(p, "must") || p == "p2":
		return "medium"
	case p == "1" || strings.Contains(p, "low") || strings.Contains(p, "minor") || strings.Contains(p, "trivial") || strings.Contains(p, "don't") || p == "p3":
		return "low"
	}
	rep.warn(row, "unknown priority %q, using medium", v)
	return "medium"
}

func mapType(v string, row int, rep *ImportReport) string {
	t := strings.ToLower(strings.TrimSpace(v))
	if t == "" {
		return "functional"
	}
	if oneOf(t, CaseTypes) {
		return t
	}
	for _, ct := range CaseTypes {
		if strings.Contains(t, ct) {
			return ct
		}
	}
	switch {
	case strings.Contains(t, "sanity"):
		return "smoke"
	case strings.Contains(t, "accessib") || strings.Contains(t, "ux") || strings.Contains(t, "ui"):
		return "usability"
	case strings.Contains(t, "load") || strings.Contains(t, "stress"):
		return "performance"
	case strings.Contains(t, "automated"), strings.Contains(t, "compatib"), strings.Contains(t, "destructive"):
		return "other"
	}
	rep.warn(row, "unknown type %q, using other", v)
	return "other"
}

func mapAutomated(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "no", "n", "false", "0", "none", "manual", "not automated", "-":
		return false
	}
	return true
}

// ---- TestRail XML ----

type trSuite struct {
	Sections []trSection `xml:"sections>section"`
}

type trSection struct {
	Name     string      `xml:"name"`
	Cases    []trCase    `xml:"cases>case"`
	Sections []trSection `xml:"sections>section"`
}

type trCase struct {
	Title      string   `xml:"title"`
	Type       string   `xml:"type"`
	Priority   string   `xml:"priority"`
	Estimate   string   `xml:"estimate"`
	References string   `xml:"references"`
	Custom     trCustom `xml:"custom"`
}

type trCustom struct {
	Preconds       string   `xml:"preconds"`
	Steps          string   `xml:"steps"`
	Expected       string   `xml:"expected"`
	StepsSeparated []trStep `xml:"steps_separated>step"`
	AutomationType struct {
		Value string `xml:"value"`
	} `xml:"automation_type"`
	Automated string  `xml:"automated"`
	Other     []trAny `xml:",any"`
}

// trAny is any other custom field in a TestRail export: plain text, or <value> for
// dropdowns, or several <item><value> entries for multi-selects.
type trAny struct {
	XMLName xml.Name
	Text    string   `xml:",chardata"`
	Value   string   `xml:"value"`
	Items   []string `xml:"item>value"`
}

type trStep struct {
	Content  string `xml:"content"`
	Expected string `xml:"expected"`
}

func parseTestRailXML(data []byte, fields []CustomField, rep *ImportReport) []importCase {
	dec := xml.NewDecoder(bytes.NewReader(data))
	// Find the root element: <suite> (suite export) or <sections> (section export).
	var root xml.StartElement
	for {
		tok, err := dec.Token()
		if err != nil {
			rep.fail(0, "could not read the XML file: %v", err)
			return nil
		}
		if se, ok := tok.(xml.StartElement); ok {
			root = se
			break
		}
	}
	var sections []trSection
	switch root.Name.Local {
	case "suite":
		var s trSuite
		if err := dec.DecodeElement(&s, &root); err != nil {
			rep.fail(0, "could not read the XML file: %v", err)
			return nil
		}
		sections = s.Sections
	case "sections":
		var s struct {
			Sections []trSection `xml:"section"`
		}
		if err := dec.DecodeElement(&s, &root); err != nil {
			rep.fail(0, "could not read the XML file: %v", err)
			return nil
		}
		sections = s.Sections
	default:
		rep.fail(0, "unexpected XML root <%s>; expected a TestRail export (<suite> or <sections>)", root.Name.Local)
		return nil
	}
	var out []importCase
	var walk func(secs []trSection, path []string)
	walk = func(secs []trSection, path []string) {
		for _, sec := range secs {
			p := append(append([]string{}, path...), strings.TrimSpace(sec.Name))
			for _, tc := range sec.Cases {
				n := len(out) + 1
				c := importCase{Row: n, Section: p, Title: strings.TrimSpace(tc.Title), Preconditions: strings.TrimSpace(tc.Custom.Preconds),
					Refs: strings.TrimSpace(tc.References), Estimate: strings.TrimSpace(tc.Estimate)}
				if c.Title == "" {
					rep.fail(n, "case number %d in section %q has no title", n, strings.Join(p, " > "))
				} else if len(c.Title) > 500 {
					rep.fail(n, "title is longer than 500 characters")
				}
				c.Priority = mapPriority(tc.Priority, n, rep)
				c.Type = mapType(tc.Type, n, rep)
				auto := tc.Custom.AutomationType.Value
				if auto == "" {
					auto = tc.Custom.Automated
				}
				c.Automated = mapAutomated(auto)
				if len(tc.Custom.StepsSeparated) > 0 {
					for _, st := range tc.Custom.StepsSeparated {
						c.Steps = append(c.Steps, Step{Content: strings.TrimSpace(st.Content), Expected: strings.TrimSpace(st.Expected)})
					}
					c.ExpectedResult = strings.TrimSpace(tc.Custom.Expected)
				} else {
					c.Steps, c.ExpectedResult = buildSteps(strings.TrimSpace(tc.Custom.Steps), "", strings.TrimSpace(tc.Custom.Expected))
				}
				if c.Steps == nil {
					c.Steps = []Step{}
				}
				c.Custom = map[int64][]string{}
				for _, o := range tc.Custom.Other {
					f, ok := fieldForHeader(fields, o.XMLName.Local)
					if !ok {
						continue
					}
					cell := strings.TrimSpace(o.Text)
					if o.Value != "" {
						cell = o.Value
					}
					if len(o.Items) > 0 {
						cell = strings.Join(o.Items, ";")
					}
					vals, err := importFieldValue(f, cell)
					if err != nil {
						rep.fail(n, "%v", err)
						continue
					}
					if len(vals) > 0 {
						c.Custom[f.ID] = vals
					}
				}
				out = append(out, c)
			}
			walk(sec.Sections, p)
		}
	}
	walk(sections, nil)
	return out
}

// ---- export ----

// exportCases writes the project's cases (same filters as the list) as CSV in the
// layout the importer reads, so an export can be edited and imported elsewhere.
func (s *Server) exportCases(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadProject(r.Context(), pid)
	if err != nil {
		return err
	}
	where, args, err := s.caseFilter(r, pid)
	if err != nil {
		return err
	}
	// Full section paths.
	rows, err := s.db.Query(r.Context(), `SELECT id, parent_id, name FROM sections WHERE project_id = ?`, pid)
	if err != nil {
		return err
	}
	type sec struct {
		parent *int64
		name   string
	}
	secs := map[int64]sec{}
	for rows.Next() {
		var id int64
		var x sec
		if err := rows.Scan(&id, &x.parent, &x.name); err != nil {
			rows.Close()
			return err
		}
		secs[id] = x
	}
	rows.Close()
	pathOf := func(id *int64) string {
		var parts []string
		for i := 0; id != nil && i < 50; i++ {
			x, ok := secs[*id]
			if !ok {
				break
			}
			parts = append([]string{x.name}, parts...)
			id = x.parent
		}
		return strings.Join(parts, " > ")
	}

	rows, err = s.db.Query(r.Context(), caseSelect+` WHERE `+where+` ORDER BY c.section_id, c.id`, args...)
	if err != nil {
		return err
	}
	var cases []Case
	for rows.Next() {
		c, err := scanCase(rows)
		if err != nil {
			rows.Close()
			return err
		}
		cases = append(cases, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if err := decorateCases(r.Context(), s.db.Conn, cases, true); err != nil {
		return err
	}
	fields, err := projectFields(r.Context(), s.db.Conn, pid)
	if err != nil {
		return err
	}
	name := strings.Map(func(r rune) rune {
		if r < 128 && (r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return r
		}
		return '-'
	}, p.Name)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-cases-%s.csv"`, name, time.Now().Format("2006-01-02")))
	_, _ = w.Write([]byte("\ufeff")) // BOM so Excel opens UTF-8 correctly
	cw := csv.NewWriter(w)
	header := append([]string{}, caseCSVHeader...)
	for _, f := range fields {
		header = append(header, f.Name)
	}
	_ = cw.Write(header)
	for _, c := range cases {
		var steps, exp []string
		for i, st := range flattenSteps(c.Steps) {
			steps = append(steps, fmt.Sprintf("%d. %s", i+1, st.Content))
			exp = append(exp, fmt.Sprintf("%d. %s", i+1, st.Expected))
		}
		auto := "no"
		if c.IsAutomated {
			auto = "yes"
		}
		record := []string{"C" + itoa(c.ID), csvSafe(pathOf(c.SectionID)), csvSafe(c.Title), c.Priority, c.Type, csvSafe(c.Preconditions),
			csvSafe(strings.Join(steps, "\n")), csvSafe(strings.Join(exp, "\n")), csvSafe(c.ExpectedResult),
			strings.Join(c.Tags, ", "), csvSafe(c.Refs), csvSafe(c.Estimate), auto}
		for _, f := range fields {
			record = append(record, csvSafe(fieldCell(c.CustomFields[f.Key])))
		}
		_ = cw.Write(record)
	}
	cw.Flush()
	return nil
}

// fieldCell formats a custom value for CSV the way the importer reads it back.
func fieldCell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []string:
		return strings.Join(x, "; ")
	case bool:
		if x {
			return "yes"
		}
		return "no"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

// fieldForHeader finds the custom field a column or XML element refers to: by name,
// by key, or by TestRail's "custom_<key>" system name.
func fieldForHeader(fields []CustomField, h string) (CustomField, bool) {
	n := normHeader(h)
	k := strings.TrimPrefix(n, "custom_")
	for _, f := range fields {
		if strings.EqualFold(f.Name, n) || f.Key == n || f.Key == k || fieldKey(f.Name, nil) == fieldKey(k, nil) {
			return f, true
		}
	}
	return CustomField{}, false
}

var caseCSVHeader = []string{"ID", "Section", "Title", "Priority", "Type", "Preconditions", "Steps", "Step Expected Results",
	"Expected Result", "Tags", "References", "Estimate", "Automated"}
