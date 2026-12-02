package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestProjectAccess checks that someone who is not a member of a project cannot read
// or change anything in it, through any endpoint.
func TestProjectAccess(t *testing.T) {
	e := newEnv(t)
	lead, lc := e.user(t, "acc-lead@test.local", "lead")
	tester, tc := e.user(t, "acc-tester@test.local", "tester")
	outsider, oc := e.user(t, "acc-out@test.local", "tester")

	var p Project
	lc.do("POST", "/projects", map[string]string{"name": "Secret project"}, 201, &p)
	var sec Section
	lc.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "S"}, 201, &sec)
	var cs Case
	lc.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{"title": "Hidden case", "section_id": sec.ID}, 201, &cs)
	var ms Milestone
	lc.do("POST", fmt.Sprintf("/projects/%d/milestones", p.ID), map[string]any{"name": "M"}, 201, &ms)
	var plan Plan
	lc.do("POST", fmt.Sprintf("/projects/%d/plans", p.ID), map[string]any{"name": "P"}, 201, &plan)
	var field CustomField
	lc.do("POST", fmt.Sprintf("/projects/%d/fields", p.ID), map[string]any{"name": "F", "type": "text"}, 201, &field)
	var shared SharedStep
	lc.do("POST", fmt.Sprintf("/projects/%d/shared-steps", p.ID), map[string]any{"title": "S", "steps": []Step{{Content: "x"}}}, 201, &shared)

	// Assigning work to a non-member is refused.
	lc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "R", "include_all": true, "assigned_to": outsider.ID}, 400, nil)
	var run Run
	lc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "R", "include_all": true}, 201, &run)
	var tests []Test
	lc.do("GET", fmt.Sprintf("/runs/%d/tests", run.ID), nil, 200, &tests)
	var res Result
	lc.do("POST", fmt.Sprintf("/tests/%d/results", tests[0].ID), map[string]any{"status": "failed"}, 201, &res)
	var att Attachment
	lc.upload("/attachments", map[string]string{"entity_type": "case", "entity_id": fmt.Sprint(cs.ID)}, "a.txt", []byte("x"), 201, &att)

	// The project does not show up for the outsider.
	var list []Project
	oc.do("GET", "/projects", nil, 200, &list)
	for _, x := range list {
		if x.ID == p.ID {
			t.Fatal("outsider can see the project in the list")
		}
	}
	// Admins see every project.
	e.admin.do("GET", fmt.Sprintf("/projects/%d", p.ID), nil, 200, nil)

	hidden := []struct{ method, path string }{
		{"GET", "/projects/%d"}, {"GET", "/projects/%d/dashboard"}, {"GET", "/projects/%d/activity"}, {"GET", "/projects/%d/members"},
		{"GET", "/projects/%d/sections"}, {"POST", "/projects/%d/sections"}, {"GET", "/projects/%d/cases"}, {"POST", "/projects/%d/cases"},
		{"GET", "/projects/%d/cases/export.csv"}, {"GET", "/projects/%d/milestones"}, {"GET", "/projects/%d/plans"},
		{"GET", "/projects/%d/runs"}, {"POST", "/projects/%d/runs"},
		{"GET", "/projects/%d/fields"}, {"GET", "/projects/%d/shared-steps"}, {"POST", "/projects/%d/shared-steps"},
	}
	for _, h := range hidden {
		path := fmt.Sprintf(h.path, p.ID)
		oc.do(h.method, path, map[string]any{"name": "x", "title": "x", "include_all": true}, 404, nil)
	}
	byID := []struct {
		method, path string
		id           int64
	}{
		{"PATCH", "/sections/%d", sec.ID},
		{"GET", "/cases/%d", cs.ID}, {"PATCH", "/cases/%d", cs.ID}, {"DELETE", "/cases/%d", cs.ID},
		{"GET", "/cases/%d/history", cs.ID}, {"GET", "/cases/%d/results", cs.ID},
		{"GET", "/milestones/%d", ms.ID}, {"GET", "/plans/%d", plan.ID},
		{"GET", "/runs/%d", run.ID}, {"PATCH", "/runs/%d", run.ID}, {"POST", "/runs/%d/close", run.ID},
		{"GET", "/runs/%d/tests", run.ID}, {"GET", "/runs/%d/export.csv", run.ID}, {"PUT", "/runs/%d/cases", run.ID},
		{"POST", "/runs/%d/results", run.ID},
		{"GET", "/tests/%d", tests[0].ID}, {"PATCH", "/tests/%d", tests[0].ID}, {"GET", "/tests/%d/results", tests[0].ID},
		{"POST", "/tests/%d/results", tests[0].ID},
		{"GET", "/attachments/%d/download", att.ID}, {"DELETE", "/attachments/%d", att.ID},
		{"GET", "/shared-steps/%d", shared.ID}, {"PATCH", "/shared-steps/%d", shared.ID},
	}
	body := map[string]any{"title": "x", "name": "x", "status": "passed", "case_ids": []int64{cs.ID},
		"results": []map[string]any{{"case_id": cs.ID, "status": "passed"}}}
	for _, b := range byID {
		oc.do(b.method, fmt.Sprintf(b.path, b.id), body, 404, nil)
	}
	oc.do("GET", fmt.Sprintf("/attachments?entity_type=case&entity_id=%d", cs.ID), nil, 404, nil)
	oc.do("GET", fmt.Sprintf("/attachments?entity_type=result&entity_id=%d", res.ID), nil, 404, nil)
	oc.upload("/attachments", map[string]string{"entity_type": "case", "entity_id": fmt.Sprint(cs.ID)}, "b.txt", []byte("x"), 404, nil)
	oc.upload(fmt.Sprintf("/projects/%d/cases/import", p.ID), nil, "c.csv", []byte("Title\nx\n"), 404, nil)

	// Lead-only endpoints: a lead from another project gets 404 too.
	_, olc := e.user(t, "acc-otherlead@test.local", "lead")
	for _, path := range []string{fmt.Sprintf("/fields/%d", field.ID), fmt.Sprintf("/shared-steps/%d", shared.ID)} {
		olc.do("PATCH", path, map[string]any{"name": "x", "title": "x"}, 404, nil)
		olc.do("DELETE", path, nil, 404, nil)
	}
	olc.do("POST", fmt.Sprintf("/projects/%d/fields", p.ID), map[string]any{"name": "G", "type": "text"}, 404, nil)

	// Nothing above changed the project.
	var c2 Case
	lc.do("GET", fmt.Sprintf("/cases/%d", cs.ID), nil, 200, &c2)
	if c2.Title != "Hidden case" || c2.IsDeleted {
		t.Fatalf("case changed: %+v", c2)
	}

	// Membership management.
	tc.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{tester.ID}}, 403, nil) // testers cannot
	lc.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{tester.ID}}, 400, nil) // lead cannot drop self
	var members []User
	lc.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{lead.ID, tester.ID}}, 200, &members)
	if len(members) != 2 {
		t.Fatalf("members: %+v", members)
	}
	tc.do("GET", fmt.Sprintf("/cases/%d", cs.ID), nil, 200, nil)
	lc.do("PATCH", fmt.Sprintf("/runs/%d", run.ID), map[string]any{"assigned_to": tester.ID}, 200, nil)
	oc.do("GET", fmt.Sprintf("/cases/%d", cs.ID), nil, 404, nil)
}

// TestClosedRunIsFrozen checks that editing a case after its run closes does not
// change what the closed run shows.
func TestClosedRunIsFrozen(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Snapshots"}, 201, &p)
	var cs Case
	c.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{"title": "Original title", "priority": "low",
		"steps": []Step{{Content: "Old step", Expected: "Old expected"}}}, 201, &cs)
	var closed, open Run
	c.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Closed", "case_ids": []int64{cs.ID}}, 201, &closed)
	c.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Open", "case_ids": []int64{cs.ID}}, 201, &open)
	var tests []Test
	c.do("GET", fmt.Sprintf("/runs/%d/tests", closed.ID), nil, 200, &tests)
	c.do("POST", fmt.Sprintf("/tests/%d/results", tests[0].ID), map[string]any{"status": "passed"}, 201, nil)
	c.do("POST", fmt.Sprintf("/runs/%d/close", closed.ID), nil, 200, nil)

	// A plan's runs are frozen when the plan closes.
	var plan Plan
	c.do("POST", fmt.Sprintf("/projects/%d/plans", p.ID), map[string]any{"name": "Plan"}, 201, &plan)
	var planRun Run
	c.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "In plan", "plan_id": plan.ID, "case_ids": []int64{cs.ID}}, 201, &planRun)
	c.do("PATCH", fmt.Sprintf("/plans/%d", plan.ID), map[string]any{"is_completed": true}, 200, nil)

	c.do("PATCH", fmt.Sprintf("/cases/%d", cs.ID), map[string]any{"title": "New title", "priority": "critical",
		"steps": []Step{{Content: "New step", Expected: "New expected"}}}, 200, nil)

	var tst Test
	c.do("GET", fmt.Sprintf("/tests/%d", tests[0].ID), nil, 200, &tst)
	if !tst.Frozen || tst.Title != "Original title" || tst.Priority != "low" || len(tst.Steps) != 1 || tst.Steps[0].Content != "Old step" {
		t.Fatalf("closed run test changed: %+v", tst)
	}
	c.do("GET", fmt.Sprintf("/runs/%d/tests", closed.ID), nil, 200, &tests)
	if tests[0].Title != "Original title" || tests[0].Steps != nil {
		t.Fatalf("closed run list: %+v", tests[0])
	}
	c.do("GET", fmt.Sprintf("/runs/%d/tests", planRun.ID), nil, 200, &tests)
	if tests[0].Title != "Original title" {
		t.Fatalf("closed plan run: %+v", tests[0])
	}
	_, csv := c.raw("GET", fmt.Sprintf("/runs/%d/export.csv", closed.ID))
	if !strings.Contains(string(csv), "Original title") || strings.Contains(string(csv), "New title") {
		t.Fatalf("csv:\n%s", csv)
	}
	c.do("GET", fmt.Sprintf("/runs/%d/tests", open.ID), nil, 200, &tests)
	if tests[0].Title != "New title" || tests[0].Frozen {
		t.Fatalf("open run should show the live case: %+v", tests[0])
	}
}

func TestLoginThrottle(t *testing.T) {
	e := newEnv(t)
	e.user(t, "throttle@test.local", "tester")
	anon := &client{t: t, base: e.base}
	bad := map[string]string{"email": "throttle@test.local", "password": "wrong-password"}
	good := map[string]string{"email": "throttle@test.local", "password": "password-123"}
	for i := 0; i < 5; i++ {
		anon.do("POST", "/auth/login", bad, 401, nil)
	}
	anon.do("POST", "/auth/login", good, 429, nil) // locked, even with the right password
	// Other accounts from the same address still work.
	e.login(t, "admin@test.local", "admin-password")
	// Unknown emails are throttled the same way, so they look like real ones.
	ghost := map[string]string{"email": "nobody@test.local", "password": "x"}
	for i := 0; i < 5; i++ {
		anon.do("POST", "/auth/login", ghost, 401, nil)
	}
	anon.do("POST", "/auth/login", ghost, 429, nil)
	// The lock lifts when the window passes.
	e.srv.limiter.now = func() time.Time { return time.Now().Add(16 * time.Minute) }
	anon.do("POST", "/auth/login", good, 200, nil)
}

func TestCaseListPaging(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Paging"}, 201, &p)
	var top, child Section
	c.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "Top"}, 201, &top)
	c.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "Child", "parent_id": top.ID}, 201, &child)
	for i := 0; i < 7; i++ {
		sec := top.ID
		if i >= 4 {
			sec = child.ID
		}
		c.do("POST", fmt.Sprintf("/projects/%d/cases", p.ID), map[string]any{"title": fmt.Sprintf("Case %d", i), "section_id": sec,
			"steps": []Step{{Content: "a", Expected: "b"}}}, 201, nil)
	}
	resp, body := c.raw("GET", fmt.Sprintf("/projects/%d/cases?limit=3&offset=3", p.ID))
	if resp.Header.Get("X-Total-Count") != "7" || strings.Count(string(body), `"title"`) != 3 {
		t.Fatalf("paging: %s %s", resp.Header.Get("X-Total-Count"), body)
	}
	var list []Case
	c.do("GET", fmt.Sprintf("/projects/%d/cases?section_id=%d", p.ID, top.ID), nil, 200, &list)
	if len(list) != 4 {
		t.Fatalf("section only: %d", len(list))
	}
	c.do("GET", fmt.Sprintf("/projects/%d/cases?section_id=%d&include_subsections=true&summary=true", p.ID, top.ID), nil, 200, &list)
	if len(list) != 7 || len(list[0].Steps) != 0 {
		t.Fatalf("subtree summary: %d %+v", len(list), list[0].Steps)
	}
	c.do("GET", fmt.Sprintf("/projects/%d/cases?limit=0", p.ID), nil, 400, nil)
}
