package api

// Integration test: runs the full API against a real, EMPTY database.
//
//	GREENLIGHT_TEST_DB_DRIVER=postgres  GREENLIGHT_TEST_DATABASE_URL=postgres://... go test ./internal/api
//	GREENLIGHT_TEST_DB_DRIVER=sqlserver GREENLIGHT_TEST_DATABASE_URL=sqlserver://... go test ./internal/api
//
// Skipped when the variables are not set.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/johnnyazzi/greenlight/backend/internal/config"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c *client) do(method, path string, body any, wantStatus int, out any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		c.t.Fatalf("%s %s: got %d want %d: %s", method, path, resp.StatusCode, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s: decode: %v: %s", method, path, err, data)
		}
	}
}

// testEnv is a server on a real database plus a signed-in admin client.
type testEnv struct {
	srv   *Server
	url   string // server root, e.g. http://127.0.0.1:1234
	base  string // API base
	admin *client
}

// newEnv starts a server against the test database. Tests share the database, so they
// use their own emails and never assume ids.
func newEnv(t *testing.T) *testEnv { return newEnvWith(t, nil) }

// newEnvWith lets a test adjust the configuration before the server starts.
func newEnvWith(t *testing.T, configure func(*config.Config)) *testEnv {
	t.Helper()
	driver, url := os.Getenv("GREENLIGHT_TEST_DB_DRIVER"), os.Getenv("GREENLIGHT_TEST_DATABASE_URL")
	if driver == "" || url == "" {
		t.Skip("set GREENLIGHT_TEST_DB_DRIVER and GREENLIGHT_TEST_DATABASE_URL to run")
	}
	database, err := db.Open(driver, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()
	if err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	cfg := config.Config{DBDriver: driver, JWTSecret: "test-secret-0123456789", DataDir: t.TempDir(),
		AdminEmail: "admin@test.local", AdminPassword: "admin-password", MaxUploadMB: 5, PasswordLogin: "all"}
	if configure != nil {
		configure(&cfg)
	}
	srv := New(cfg, database)
	if err := srv.EnsureAdmin(ctx); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Router())
	t.Cleanup(ts.Close)
	srv.cfg.PublicURL = ts.URL
	e := &testEnv{srv: srv, url: ts.URL, base: ts.URL + "/api/v1"}
	e.admin = e.login(t, "admin@test.local", "admin-password")
	return e
}

func (e *testEnv) login(t *testing.T, email, password string) *client {
	t.Helper()
	c := &client{t: t, base: e.base}
	var out struct {
		Token string `json:"token"`
	}
	c.do("POST", "/auth/login", map[string]string{"email": email, "password": password}, 200, &out)
	c.token = out.Token
	return c
}

// user creates a user with the given role and returns them signed in.
func (e *testEnv) user(t *testing.T, email, role string) (User, *client) {
	t.Helper()
	var u User
	e.admin.do("POST", "/users", map[string]string{"email": email, "name": email, "role": role, "password": "password-123"}, 201, &u)
	return u, e.login(t, email, "password-123")
}

// raw sends a request and returns the response without decoding it.
func (c *client) raw(method, path string) (*http.Response, []byte) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+path, nil)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// upload posts a multipart form with one file.
func (c *client) upload(path string, fields map[string]string, filename string, content []byte, wantStatus int, out any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		c.t.Fatalf("POST %s: got %d want %d: %s", path, resp.StatusCode, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("decode: %v: %s", err, data)
		}
	}
}

func TestFullFlow(t *testing.T) {
	e := newEnv(t)
	c := &client{t: t, base: e.base}

	// --- auth ---
	c.do("GET", "/projects", nil, 401, nil)
	c.do("POST", "/auth/login", map[string]string{"email": "admin@test.local", "password": "wrong"}, 401, nil)
	var login struct {
		Token string `json:"token"`
		User  User   `json:"user"`
	}
	c.do("POST", "/auth/login", map[string]string{"email": "ADMIN@test.local", "password": "admin-password"}, 200, &login)
	if login.User.Role != "admin" {
		t.Fatalf("role %q", login.User.Role)
	}
	c.token = login.Token

	// --- users & roles ---
	var tester User
	c.do("POST", "/users", map[string]string{"email": "tess@test.local", "name": "Tess Tester", "role": "tester", "password": "tester-pass"}, 201, &tester)
	c.do("POST", "/users", map[string]string{"email": "tess@test.local", "name": "Dup", "role": "tester", "password": "tester-pass"}, 409, nil)
	c.do("POST", "/users", map[string]string{"email": "nopw@test.local", "name": "No password", "role": "tester"}, 400, nil) // required without SSO
	var viewer User
	c.do("POST", "/users", map[string]string{"email": "vic@test.local", "name": "Vic Viewer", "role": "viewer", "password": "viewer-pass"}, 201, &viewer)
	tc := &client{t: t, base: c.base}
	tc.do("POST", "/auth/login", map[string]string{"email": "tess@test.local", "password": "tester-pass"}, 200, &login)
	tc.token = login.Token
	vc := &client{t: t, base: c.base}
	vc.do("POST", "/auth/login", map[string]string{"email": "vic@test.local", "password": "viewer-pass"}, 200, &login)
	vc.token = login.Token
	tc.do("POST", "/projects", map[string]string{"name": "Nope"}, 403, nil)
	tc.do("POST", "/users", map[string]string{"email": "x@y.z", "name": "x", "role": "admin", "password": "12345678"}, 403, nil)

	// --- project, sections, cases ---
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Web App", "description": "Main product"}, 201, &p)
	tc.do("GET", fmt.Sprintf("/projects/%d", p.ID), nil, 404, nil) // not a member yet
	var me User
	c.do("GET", "/auth/me", nil, 200, &me)
	c.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{me.ID, tester.ID, viewer.ID}}, 200, nil)
	var root, child Section
	c.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "Login"}, 201, &root)
	c.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "SSO", "parent_id": root.ID}, 201, &child)
	c.do("PATCH", fmt.Sprintf("/sections/%d", root.ID), map[string]any{"parent_id": child.ID}, 400, nil) // cycle

	var cases []Case
	for i, title := range []string{"Valid login", "Wrong password", "SSO redirect", "Logout"} {
		sec := root.ID
		if i == 2 {
			sec = child.ID
		}
		var cs Case
		tc.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{
			"section_id": sec, "title": title, "priority": "high", "type": "functional",
			"steps": []Step{{Content: "Open /login", Expected: "Form shows"}, {Content: "Submit", Expected: "Dashboard"}},
			"tags":  []string{"Smoke", "auth", "smoke"}, "is_automated": i%2 == 0,
		}, 201, &cs)
		cases = append(cases, cs)
	}
	if got := strings.Join(cases[0].Tags, ","); got != "smoke,auth" {
		t.Fatalf("tags %q", got)
	}
	vc.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{"title": "x"}, 403, nil)
	tc.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{"title": "x", "priority": "urgent"}, 400, nil)

	var list []Case
	c.do("GET", fmt.Sprintf("/projects/%d/cases?q=PASSWORD", p.ID), nil, 200, &list)
	if len(list) != 1 || list[0].Title != "Wrong password" {
		t.Fatalf("search: %+v", list)
	}
	c.do("GET", fmt.Sprintf("/projects/%d/cases?tag=auth&automated=true", p.ID), nil, 200, &list)
	if len(list) != 2 {
		t.Fatalf("tag filter: %d", len(list))
	}

	var updated Case
	tc.do("PATCH", fmt.Sprintf("/cases/%d", cases[1].ID), map[string]any{"title": "Wrong password shows error", "priority": "critical"}, 200, &updated)
	if updated.Priority != "critical" || updated.UpdatedByName == nil || *updated.UpdatedByName != "Tess Tester" {
		t.Fatalf("update: %+v", updated)
	}
	var hist []AuditEntry
	c.do("GET", fmt.Sprintf("/cases/%d/history", cases[1].ID), nil, 200, &hist)
	if len(hist) != 2 || hist[0].Action != "updated" || !strings.Contains(string(hist[0].Changes), "critical") {
		t.Fatalf("history: %+v", hist)
	}

	// --- milestone, plan, runs ---
	var ms Milestone
	c.do("POST", fmt.Sprintf("/projects/%d/milestones", p.ID), map[string]any{"name": "Release 1.0", "due_date": "2026-12-31"}, 201, &ms)
	if ms.DueDate == nil || ms.DueDate.Format("2006-01-02") != "2026-12-31" {
		t.Fatalf("due date %+v", ms.DueDate)
	}
	var plan Plan
	c.do("POST", fmt.Sprintf("/projects/%d/plans", p.ID), map[string]any{"name": "1.0 regression", "milestone_id": ms.ID}, 201, &plan)

	var run Run
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Chrome", "plan_id": plan.ID, "include_all": true, "assigned_to": tester.ID}, 201, &run)
	if run.Stats.Total != 4 || run.Stats.Untested != 4 || run.MilestoneID == nil || *run.MilestoneID != ms.ID {
		t.Fatalf("run: %+v", run)
	}
	var run2 Run
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Firefox", "plan_id": plan.ID, "case_ids": []int64{cases[0].ID, cases[1].ID}}, 201, &run2)
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Bad", "case_ids": []int64{999999}}, 400, nil)

	var tests []Test
	c.do("GET", fmt.Sprintf("/runs/%d/tests", run.ID), nil, 200, &tests)
	if len(tests) != 4 || tests[0].AssignedToName == nil {
		t.Fatalf("tests: %+v", tests)
	}

	// --- results ---
	var res Result
	tc.do("POST", fmt.Sprintf("/tests/%d/results", tests[0].ID), map[string]any{"status": "passed", "comment": "ok", "elapsed": "1m"}, 201, &res)
	tc.do("POST", fmt.Sprintf("/tests/%d/results", tests[1].ID), map[string]any{"status": "failed", "comment": "500 error", "defects": []string{"WEB-12, WEB-13"}}, 201, &res)
	if len(res.Defects) != 2 || res.RunName != "Chrome" {
		t.Fatalf("result: %+v", res)
	}
	tc.do("POST", fmt.Sprintf("/tests/%d/results", tests[2].ID), map[string]any{"status": "untested"}, 400, nil)
	vc.do("POST", fmt.Sprintf("/tests/%d/results", tests[2].ID), map[string]any{"status": "passed"}, 403, nil)

	// Attachment on the failed result.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("entity_type", "result")
	_ = mw.WriteField("entity_id", fmt.Sprint(res.ID))
	fw, _ := mw.CreateFormFile("file", "screenshot.png")
	_, _ = fw.Write([]byte("\x89PNG fake image"))
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+"/attachments", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tc.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 201 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload: %v %d %s", err, resp.StatusCode, b)
	}
	var att Attachment
	_ = json.NewDecoder(resp.Body).Decode(&att)
	resp.Body.Close()
	var atts []Attachment
	c.do("GET", fmt.Sprintf("/attachments?entity_type=result&entity_id=%d", res.ID), nil, 200, &atts)
	if len(atts) != 1 || atts[0].SizeBytes != 15 {
		t.Fatalf("attachments: %+v", atts)
	}
	req, _ = http.NewRequest("GET", fmt.Sprintf("%s/attachments/%d/download", c.base, att.ID), nil)
	req.Header.Set("Authorization", "Bearer "+vc.token)
	resp, _ = http.DefaultClient.Do(req)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "\x89PNG fake image" || !strings.Contains(resp.Header.Get("Content-Disposition"), "screenshot.png") {
		t.Fatalf("download: %d %q", resp.StatusCode, body)
	}

	// --- API token + bulk results by case (CI integration) ---
	var tok APIToken
	tc.do("POST", "/tokens", map[string]string{"name": "CI"}, 201, &tok)
	if !strings.HasPrefix(tok.Token, "glt_") {
		t.Fatalf("token %q", tok.Token)
	}
	ci := &client{t: t, base: c.base, token: tok.Token}
	var bulk []Result
	ci.do("POST", fmt.Sprintf("/runs/%d/results", run2.ID), map[string]any{"results": []map[string]any{
		{"case_id": cases[0].ID, "status": "passed"},
		{"case_id": cases[1].ID, "status": "blocked", "comment": "env down"},
	}}, 201, &bulk)
	if len(bulk) != 2 {
		t.Fatalf("bulk: %+v", bulk)
	}
	ci.do("POST", fmt.Sprintf("/runs/%d/results", run2.ID), map[string]any{"results": []map[string]any{{"case_id": cases[3].ID, "status": "passed"}}}, 400, nil)
	ci.do("POST", fmt.Sprintf("/runs/%d/results", run2.ID), map[string]any{"add_missing": true, "results": []map[string]any{{"case_id": cases[3].ID, "status": "retest"}}}, 201, &bulk)
	c.do("GET", fmt.Sprintf("/runs/%d", run2.ID), nil, 200, &run2)
	if run2.Stats.Total != 3 || run2.Stats.Passed != 1 || run2.Stats.Blocked != 1 || run2.Stats.Retest != 1 || run2.Stats.Progress != 100 {
		t.Fatalf("run2 stats: %+v", run2.Stats)
	}

	var caseRes []Result
	c.do("GET", fmt.Sprintf("/cases/%d/results", cases[1].ID), nil, 200, &caseRes)
	if len(caseRes) != 2 {
		t.Fatalf("case results: %+v", caseRes)
	}

	// Change run membership: drop case 3, keep others.
	c.do("PUT", fmt.Sprintf("/runs/%d/cases", run.ID), map[string]any{"case_ids": []int64{cases[0].ID, cases[1].ID, cases[2].ID}}, 200, &run)
	if run.Stats.Total != 3 {
		t.Fatalf("set cases: %+v", run.Stats)
	}

	// --- rollups ---
	c.do("GET", fmt.Sprintf("/plans/%d", plan.ID), nil, 200, &plan)
	if plan.RunCount != 2 || plan.Stats.Total != 6 || len(plan.Runs) != 2 {
		t.Fatalf("plan: %+v", plan)
	}
	c.do("GET", fmt.Sprintf("/milestones/%d", ms.ID), nil, 200, &ms)
	if ms.Stats.Total != 6 || ms.Stats.Passed != 2 {
		t.Fatalf("milestone: %+v", ms.Stats)
	}
	var dash Dashboard
	c.do("GET", fmt.Sprintf("/projects/%d/dashboard?days=7", p.ID), nil, 200, &dash)
	if len(dash.Activity) != 7 || dash.Testers[0].Name != "Tess Tester" || dash.Testers[0].Total != 5 || dash.CasesByPrio["high"] != 3 || dash.AutomatedCases != 2 {
		t.Fatalf("dashboard: %+v", dash)
	}
	last := dash.Activity[6]
	if last.Passed != 2 || last.Failed != 1 || last.Blocked != 1 || last.Retest != 1 {
		t.Fatalf("today's activity: %+v", last)
	}

	// --- CSV export ---
	req, _ = http.NewRequest("GET", fmt.Sprintf("%s/runs/%d/export.csv", c.base, run.ID), nil)
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, _ = http.DefaultClient.Do(req)
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 4 || !strings.Contains(string(body), "WEB-12,WEB-13") {
		t.Fatalf("csv:\n%s", body)
	}

	// --- close run, closed runs reject results ---
	c.do("POST", fmt.Sprintf("/runs/%d/close", run.ID), nil, 200, &run)
	tc.do("POST", fmt.Sprintf("/tests/%d/results", tests[0].ID), map[string]any{"status": "passed"}, 400, nil)

	// --- deletes ---
	c.do("DELETE", fmt.Sprintf("/sections/%d", child.ID), nil, 204, nil)
	c.do("GET", fmt.Sprintf("/projects/%d/cases", p.ID), nil, 200, &list)
	if len(list) != 3 {
		t.Fatalf("after section delete: %d cases", len(list))
	}
	c.do("DELETE", fmt.Sprintf("/milestones/%d", ms.ID), nil, 204, nil)
	c.do("DELETE", fmt.Sprintf("/plans/%d", plan.ID), nil, 204, nil)
	var runs []Run
	c.do("GET", fmt.Sprintf("/projects/%d/runs", p.ID), nil, 200, &runs)
	if len(runs) != 0 {
		t.Fatalf("runs after plan delete: %d", len(runs))
	}
	var act []AuditEntry
	c.do("GET", fmt.Sprintf("/projects/%d/activity", p.ID), nil, 200, &act)
	if len(act) < 10 {
		t.Fatalf("activity: %d", len(act))
	}
	c.do("DELETE", fmt.Sprintf("/projects/%d", p.ID), nil, 204, nil)
	c.do("GET", fmt.Sprintf("/projects/%d", p.ID), nil, 404, nil)
}
