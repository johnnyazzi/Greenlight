package api

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCustomFields(t *testing.T) {
	e := newEnv(t)
	lead, lc := e.user(t, "cf-lead@test.local", "lead")
	tester, tc := e.user(t, "cf-tester@test.local", "tester")
	var p Project
	lc.do("POST", "/projects", map[string]string{"name": "Custom fields"}, 201, &p)
	lc.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{lead.ID, tester.ID}}, 200, nil)
	fp := fmt.Sprintf("/projects/%d/fields", p.ID)

	tc.do("POST", fp, map[string]any{"name": "Browser", "type": "dropdown", "options": []string{"Chrome"}}, 403, nil)
	lc.do("POST", fp, map[string]any{"name": "Browser", "type": "dropdown"}, 400, nil) // needs options
	lc.do("POST", fp, map[string]any{"name": "X", "type": "colour"}, 400, nil)
	var browser, platforms, points, reviewed, due, notes, link CustomField
	lc.do("POST", fp, map[string]any{"name": "Browser", "type": "dropdown", "options": []string{"Chrome", "Firefox", "Safari"}}, 201, &browser)
	lc.do("POST", fp, map[string]any{"name": "browser", "type": "text"}, 409, nil)
	lc.do("POST", fp, map[string]any{"name": "Platforms", "type": "multi_select", "options": []string{"iOS", "Android", "Web"}}, 201, &platforms)
	lc.do("POST", fp, map[string]any{"name": "Story points", "type": "number"}, 201, &points)
	lc.do("POST", fp, map[string]any{"name": "Reviewed?", "type": "checkbox"}, 201, &reviewed)
	lc.do("POST", fp, map[string]any{"name": "Due", "type": "date"}, 201, &due)
	lc.do("POST", fp, map[string]any{"name": "Notes", "type": "long_text"}, 201, &notes)
	lc.do("POST", fp, map[string]any{"name": "Spec link", "type": "url"}, 201, &link)
	if browser.Key != "browser" || points.Key != "story_points" || reviewed.Key != "reviewed" {
		t.Fatalf("keys: %s %s %s", browser.Key, points.Key, reviewed.Key)
	}

	cp := fmt.Sprintf("/projects/%d/cases", p.ID)
	var c1 Case
	tc.do("POST", cp, map[string]any{"title": "With values", "custom_fields": map[string]any{
		"browser": "chrome", "platforms": []string{"web", "iOS", "Web"}, "story_points": 3.5, "reviewed": true,
		"due": "2026-12-24", "notes": "Long\nnotes", "spec_link": "https://example.com/spec",
	}}, 201, &c1)
	want := map[string]any{"browser": "Chrome", "platforms": []any{"Web", "iOS"}, "story_points": 3.5, "reviewed": true,
		"due": "2026-12-24", "notes": "Long\nnotes", "spec_link": "https://example.com/spec"}
	var got Case
	tc.do("GET", fmt.Sprintf("/cases/%d", c1.ID), nil, 200, fresh(&got))
	if !reflect.DeepEqual(got.CustomFields, want) {
		t.Fatalf("values:\n got %#v\nwant %#v", got.CustomFields, want)
	}
	for _, bad := range []map[string]any{
		{"browser": "Edge"}, {"platforms": []string{"Windows"}}, {"story_points": "lots"}, {"reviewed": "yes"},
		{"due": "next week"}, {"spec_link": "example.com"}, {"nope": 1},
	} {
		tc.do("POST", cp, map[string]any{"title": "Bad", "custom_fields": bad}, 400, nil)
	}

	// Filters.
	var c2, c3 Case
	tc.do("POST", cp, map[string]any{"title": "Firefox one", "custom_fields": map[string]any{"browser": "Firefox", "platforms": []string{"Android"}}}, 201, &c2)
	tc.do("POST", cp, map[string]any{"title": "No values"}, 201, &c3)
	titles := func(q string) string {
		var list []Case
		tc.do("GET", cp+"?"+q, nil, 200, &list)
		var out []string
		for _, c := range list {
			out = append(out, c.Title)
		}
		return strings.Join(out, "|")
	}
	for q, wantTitles := range map[string]string{
		"cf_browser=Chrome":            "With values",
		"cf_browser=none":              "No values",
		"cf_platforms=ios":             "With values",
		"cf_platforms=Android":         "Firefox one",
		"cf_reviewed=true":             "With values",
		"cf_reviewed=false":            "Firefox one|No values",
		"cf_notes=NOTES":               "With values",
		"cf_browser=Firefox&q=firefox": "Firefox one",
	} {
		if g := titles(q); g != wantTitles {
			t.Errorf("filter %s: got %q want %q", q, g, wantTitles)
		}
	}
	tc.do("GET", cp+"?cf_browser=Edge", nil, 400, nil)

	// Update: partial changes, null clears, history records the change.
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c1.ID), map[string]any{"custom_fields": map[string]any{"browser": "Safari", "notes": nil}}, 200, fresh(&got))
	if got.CustomFields["browser"] != "Safari" || got.CustomFields["notes"] != nil || got.CustomFields["story_points"] != 3.5 {
		t.Fatalf("update: %#v", got.CustomFields)
	}
	var hist []AuditEntry
	tc.do("GET", fmt.Sprintf("/cases/%d/history", c1.ID), nil, 200, fresh(&hist))
	if !strings.Contains(string(hist[0].Changes), `"custom.browser":{"from":"Chrome","to":"Safari"}`) {
		t.Fatalf("history: %s", hist[0].Changes)
	}

	// Required fields: needed on create, cannot be cleared, but old cases can still be edited.
	lc.do("PATCH", fmt.Sprintf("/fields/%d", browser.ID), map[string]any{"is_required": true}, 200, nil)
	tc.do("POST", cp, map[string]any{"title": "Missing browser"}, 400, nil)
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c1.ID), map[string]any{"custom_fields": map[string]any{"browser": nil}}, 400, nil)
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c3.ID), map[string]any{"title": "No values (edited)"}, 200, nil)
	lc.do("PATCH", fmt.Sprintf("/fields/%d", browser.ID), map[string]any{"is_required": false, "options": []string{"Chrome", "Firefox", "Safari", "Edge"}}, 200, nil)
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c3.ID), map[string]any{"custom_fields": map[string]any{"browser": "edge"}}, 200, fresh(&got))
	if got.CustomFields["browser"] != "Edge" {
		t.Fatalf("new option: %#v", got.CustomFields)
	}

	// Runs show values; closed runs keep the values they were tested with.
	var run Run
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "R", "case_ids": []int64{c1.ID}}, 201, &run)
	var tests []Test
	tc.do("GET", fmt.Sprintf("/runs/%d/tests", run.ID), nil, 200, fresh(&tests))
	var tst Test
	tc.do("GET", fmt.Sprintf("/tests/%d", tests[0].ID), nil, 200, fresh(&tst))
	if tst.CustomFields["browser"] != "Safari" {
		t.Fatalf("live test: %#v", tst.CustomFields)
	}
	tc.do("POST", fmt.Sprintf("/runs/%d/close", run.ID), nil, 200, nil)
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c1.ID), map[string]any{"custom_fields": map[string]any{"browser": "Chrome"}}, 200, nil)
	tc.do("GET", fmt.Sprintf("/tests/%d", tests[0].ID), nil, 200, fresh(&tst))
	if !tst.Frozen || tst.CustomFields["browser"] != "Safari" {
		t.Fatalf("frozen test: %#v", tst.CustomFields)
	}

	// Export includes a column per field; importing it into a project with the same
	// fields reproduces the values.
	_, csvData := tc.raw("GET", fmt.Sprintf("/projects/%d/cases/export.csv", p.ID))
	if !strings.Contains(string(csvData), "Story points") || !strings.Contains(string(csvData), "Web; iOS") {
		t.Fatalf("export:\n%s", csvData)
	}
	var p2 Project
	lc.do("POST", "/projects", map[string]string{"name": "Custom fields copy"}, 201, &p2)
	var fields []CustomField
	lc.do("GET", fp, nil, 200, &fields)
	for _, f := range fields {
		lc.do("POST", fmt.Sprintf("/projects/%d/fields", p2.ID), map[string]any{"name": f.Name, "type": f.Type, "options": f.Options}, 201, nil)
	}
	var rep ImportReport
	lc.upload(fmt.Sprintf("/projects/%d/cases/import", p2.ID), nil, "cf.csv", csvData, 201, fresh(&rep))
	if len(rep.IgnoredColumns) != 0 || len(rep.Warnings) != 0 {
		t.Fatalf("import report: %+v", rep)
	}
	var copied []Case
	lc.do("GET", fmt.Sprintf("/projects/%d/cases?q=with+values", p2.ID), nil, 200, fresh(&copied))
	tc.do("GET", fmt.Sprintf("/cases/%d", c1.ID), nil, 200, fresh(&got))
	if len(copied) != 1 || !reflect.DeepEqual(copied[0].CustomFields, got.CustomFields) {
		t.Fatalf("round trip:\n%#v\n%#v", copied, got.CustomFields)
	}

	// Import validation, and TestRail XML custom elements.
	lc.upload(fmt.Sprintf("/projects/%d/cases/import", p2.ID), map[string]string{"dry_run": "true"}, "bad.csv",
		[]byte("Title,Browser,Story points\nA,Netscape,1\nB,Chrome,many\n"), 200, fresh(&rep))
	if len(rep.Errors) != 2 || rep.Errors[0].Row != 2 || rep.Errors[1].Row != 3 {
		t.Fatalf("import errors: %+v", rep.Errors)
	}
	xmlData := `<suite><sections><section><name>X</name><cases><case><title>From XML</title><custom>
		<custom_browser><id>2</id><value>Firefox</value></custom_browser>
		<platforms><item><value>iOS</value></item><item><value>Web</value></item></platforms>
		<story_points>8</story_points></custom></case></cases></section></sections></suite>`
	lc.upload(fmt.Sprintf("/projects/%d/cases/import", p2.ID), nil, "s.xml", []byte(xmlData), 201, fresh(&rep))
	lc.do("GET", fmt.Sprintf("/projects/%d/cases?q=from+xml", p2.ID), nil, 200, fresh(&copied))
	if !reflect.DeepEqual(copied[0].CustomFields, map[string]any{"browser": "Firefox", "platforms": []any{"iOS", "Web"}, "story_points": 8.0}) {
		t.Fatalf("xml custom: %#v", copied[0].CustomFields)
	}

	// Deleting a field removes its values.
	lc.do("DELETE", fmt.Sprintf("/fields/%d", points.ID), nil, 204, nil)
	tc.do("GET", fmt.Sprintf("/cases/%d", c1.ID), nil, 200, fresh(&got))
	if _, ok := got.CustomFields["story_points"]; ok {
		t.Fatalf("deleted field still has a value: %#v", got.CustomFields)
	}
}

func TestSharedSteps(t *testing.T) {
	e := newEnv(t)
	lead, lc := e.user(t, "ss-lead@test.local", "lead")
	tester, tc := e.user(t, "ss-tester@test.local", "tester")
	var p, other Project
	lc.do("POST", "/projects", map[string]string{"name": "Shared steps"}, 201, &p)
	lc.do("POST", "/projects", map[string]string{"name": "Other"}, 201, &other)
	lc.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{lead.ID, tester.ID}}, 200, nil)
	sp := fmt.Sprintf("/projects/%d/shared-steps", p.ID)

	tc.do("POST", sp, map[string]any{"title": "Empty", "steps": []Step{{}}}, 400, nil)
	var login SharedStep
	tc.do("POST", sp, map[string]any{"title": "Sign in", "steps": []Step{
		{Content: "Open /login", Expected: "Form shows"}, {Content: "Submit credentials", Expected: "Dashboard"}}}, 201, &login)
	one := login.ID
	tc.do("POST", sp, map[string]any{"title": "Nested", "steps": []Step{{SharedStepID: &one}}}, 400, nil)
	var foreign SharedStep
	lc.do("POST", fmt.Sprintf("/projects/%d/shared-steps", other.ID), map[string]any{"title": "Foreign", "steps": []Step{{Content: "x"}}}, 201, &foreign)

	cp := fmt.Sprintf("/projects/%d/cases", p.ID)
	tc.do("POST", cp, map[string]any{"title": "Uses foreign", "steps": []Step{{SharedStepID: &foreign.ID}}}, 400, nil)
	var c Case
	tc.do("POST", cp, map[string]any{"title": "Checkout", "steps": []Step{
		{Content: "Clear cookies"}, {SharedStepID: &one, Content: "ignored"}, {Content: "Buy", Expected: "Order placed"}}}, 201, &c)
	if len(c.Steps) != 3 || c.Steps[1].SharedTitle != "Sign in" || len(c.Steps[1].Shared) != 2 || c.Steps[1].Content != "" {
		t.Fatalf("expanded case: %+v", c.Steps)
	}
	var c2 Case
	tc.do("POST", cp, map[string]any{"title": "Profile", "steps": []Step{{SharedStepID: &one}}}, 201, &c2)
	var got SharedStep
	tc.do("GET", fmt.Sprintf("/shared-steps/%d", one), nil, 200, &got)
	if got.UsedBy != 2 || len(got.Cases) != 2 {
		t.Fatalf("usage: %+v", got)
	}

	// Two runs: one stays open, one is closed before the shared steps change.
	var open, closed Run
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Open", "case_ids": []int64{c.ID}}, 201, &open)
	tc.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "Closed", "case_ids": []int64{c.ID}}, 201, &closed)
	testOf := func(runID int64) Test {
		var tests []Test
		tc.do("GET", fmt.Sprintf("/runs/%d/tests", runID), nil, 200, fresh(&tests))
		var tst Test
		tc.do("GET", fmt.Sprintf("/tests/%d", tests[0].ID), nil, 200, fresh(&tst))
		return tst
	}
	flat := testOf(open.ID).Steps
	if len(flat) != 4 || flat[1].Content != "Open /login" || flat[1].SharedTitle != "Sign in" || flat[3].SharedStepID != nil {
		t.Fatalf("flattened: %+v", flat)
	}
	tc.do("POST", fmt.Sprintf("/runs/%d/close", closed.ID), nil, 200, nil)

	tc.do("PATCH", fmt.Sprintf("/shared-steps/%d", one), map[string]any{"steps": []Step{
		{Content: "Open /signin", Expected: "Form shows"}, {Content: "Enter 2FA code"}, {Content: "Submit", Expected: "Dashboard"}}}, 200, nil)
	var after Case
	tc.do("GET", fmt.Sprintf("/cases/%d", c.ID), nil, 200, &after) // fresh variable
	if after.Steps[1].Shared[0].Content != "Open /signin" || len(after.Steps[1].Shared) != 3 {
		t.Fatalf("case did not follow the shared steps: %+v", after.Steps)
	}
	if s := testOf(open.ID).Steps; len(s) != 5 || s[1].Content != "Open /signin" {
		t.Fatalf("open run: %+v", s)
	}
	if s := testOf(closed.ID).Steps; len(s) != 4 || s[1].Content != "Open /login" {
		t.Fatalf("closed run changed: %+v", s)
	}
	_, csvData := tc.raw("GET", fmt.Sprintf("/projects/%d/cases/export.csv?q=checkout", p.ID))
	if !strings.Contains(string(csvData), "3. Enter 2FA code") {
		t.Fatalf("export not flattened:\n%s", csvData)
	}

	// Editing a case with an unchanged placeholder does not record a steps change.
	tc.do("PATCH", fmt.Sprintf("/cases/%d", c.ID), map[string]any{"title": "Checkout v2", "steps": after.Steps}, 200, nil)
	var hist []AuditEntry
	tc.do("GET", fmt.Sprintf("/cases/%d/history", c.ID), nil, 200, fresh(&hist))
	if strings.Contains(string(hist[0].Changes), `"steps"`) {
		t.Fatalf("spurious steps change: %s", hist[0].Changes)
	}

	// Deleting the shared steps copies them into the cases that used them.
	tc.do("DELETE", fmt.Sprintf("/shared-steps/%d", one), nil, 403, nil)
	lc.do("DELETE", fmt.Sprintf("/shared-steps/%d", one), nil, 204, nil)
	var inlined, inlined2 Case // fresh values: decoding into a used struct keeps stale fields
	tc.do("GET", fmt.Sprintf("/cases/%d", c.ID), nil, 200, &inlined)
	if len(inlined.Steps) != 5 || inlined.Steps[1].Content != "Open /signin" || inlined.Steps[1].SharedStepID != nil || inlined.Steps[1].Shared != nil {
		t.Fatalf("inlined: %+v", inlined.Steps)
	}
	tc.do("GET", fmt.Sprintf("/cases/%d", c2.ID), nil, 200, &inlined2)
	if len(inlined2.Steps) != 3 || inlined2.Steps[0].SharedStepID != nil {
		t.Fatalf("inlined c2: %+v", inlined2.Steps)
	}
	tc.do("GET", fmt.Sprintf("/shared-steps/%d", one), nil, 404, nil)
}

// TestLargeIDLists makes sure lists longer than SQL Server's 2100-parameter limit work.
func TestLargeIDLists(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Big"}, 201, &p)
	var csv strings.Builder
	csv.WriteString("Title\n")
	const n = 2300
	for i := 0; i < n; i++ {
		fmt.Fprintf(&csv, "Case %d\n", i)
	}
	var rep ImportReport
	c.upload(fmt.Sprintf("/projects/%d/cases/import", p.ID), nil, "big.csv", []byte(csv.String()), 201, fresh(&rep))
	resp, _ := c.raw("GET", fmt.Sprintf("/projects/%d/cases?limit=1", p.ID))
	if resp.Header.Get("X-Total-Count") != fmt.Sprint(n) {
		t.Fatalf("total %s", resp.Header.Get("X-Total-Count"))
	}
	var cases []Case
	c.do("GET", fmt.Sprintf("/projects/%d/cases?summary=true", p.ID), nil, 200, &cases)
	ids := make([]int64, len(cases))
	for i, x := range cases {
		ids[i] = x.ID
	}
	var run Run
	c.do("POST", fmt.Sprintf("/projects/%d/runs", p.ID), map[string]any{"name": "All by id", "case_ids": ids}, 201, &run)
	if run.Stats.Total != n {
		t.Fatalf("run total %d", run.Stats.Total)
	}
	results := make([]map[string]any, n)
	for i, id := range ids {
		results[i] = map[string]any{"case_id": id, "status": "passed"}
	}
	var res []Result
	c.do("POST", fmt.Sprintf("/runs/%d/results", run.ID), map[string]any{"results": results}, 201, &res)
	if len(res) != n {
		t.Fatalf("results %d", len(res))
	}
	c.do("PUT", fmt.Sprintf("/runs/%d/cases", run.ID), map[string]any{"case_ids": ids[:50]}, 200, &run)
	if run.Stats.Total != 50 {
		t.Fatalf("after removing: %d", run.Stats.Total)
	}
}

// fresh zeroes v before decoding into it. encoding/json merges into existing maps
// and slices, which would hide values the server removed.
func fresh[T any](v *T) *T {
	var zero T
	*v = zero
	return v
}
