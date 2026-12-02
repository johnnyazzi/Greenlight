package api

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func casesBySectionPath(t *testing.T, c *client, pid int64) map[string]Case {
	t.Helper()
	var secs []Section
	c.do("GET", fmt.Sprintf("/projects/%d/sections", pid), nil, 200, &secs)
	byID := map[int64]Section{}
	for _, s := range secs {
		byID[s.ID] = s
	}
	path := func(id *int64) string {
		var parts []string
		for id != nil {
			s := byID[*id]
			parts = append([]string{s.Name}, parts...)
			id = s.ParentID
		}
		return strings.Join(parts, " > ")
	}
	var cases []Case
	c.do("GET", fmt.Sprintf("/projects/%d/cases", pid), nil, 200, &cases)
	out := map[string]Case{}
	for _, cs := range cases {
		out[path(cs.SectionID)+" / "+cs.Title] = cs
	}
	return out
}

const testrailCSV = "\ufeffID,Title,Section,Section Hierarchy,Priority,Type,Preconditions,Steps (Step),Steps (Expected Result),Labels,References,Automation Type,Custom Thing\n" +
	"C1,Sign in works,Login,Accounts > Login,High,Smoke & Sanity,User exists,Open /login,Form shows,\"auth; smoke\",WEB-1,Automated,x\n" +
	",,,,,,,Submit valid credentials,Dashboard opens,,,,\n" +
	",,,,,,,Check greeting,Shows user name,,,,\n" +
	"C2,'=Formula-looking title,Login,Accounts > Login,P3,Regression,,Do a thing,,,,None,\n" +
	"C3,No section case,,,Critical,Exotic Type,,,,,,,\n"

func TestImportCSV(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Import CSV"}, 201, &p)
	path := fmt.Sprintf("/projects/%d/cases/import", p.ID)

	var rep ImportReport
	c.upload(path, map[string]string{"dry_run": "true"}, "export.csv", []byte(testrailCSV), 200, &rep)
	if rep.Format != "csv" || rep.CasesFound != 3 || rep.Created != 0 || len(rep.Errors) != 0 ||
		!reflect.DeepEqual(rep.SectionsToCreate, []string{"Accounts", "Accounts > Login"}) ||
		!reflect.DeepEqual(rep.IgnoredColumns, []string{"Custom Thing"}) || len(rep.Warnings) != 1 {
		t.Fatalf("dry run: %+v", rep)
	}
	if n := len(casesBySectionPath(t, c, p.ID)); n != 0 {
		t.Fatalf("dry run wrote %d cases", n)
	}

	c.upload(path, nil, "export.csv", []byte(testrailCSV), 201, &rep)
	if rep.Created != 3 || rep.SectionsCreated != 2 {
		t.Fatalf("import: %+v", rep)
	}
	got := casesBySectionPath(t, c, p.ID)
	c1 := got["Accounts > Login / Sign in works"]
	wantSteps := []Step{{Content: "Open /login", Expected: "Form shows"}, {Content: "Submit valid credentials", Expected: "Dashboard opens"}, {Content: "Check greeting", Expected: "Shows user name"}}
	if !reflect.DeepEqual(c1.Steps, wantSteps) || c1.Priority != "high" || c1.Type != "smoke" || !c1.IsAutomated ||
		!reflect.DeepEqual(c1.Tags, []string{"auth", "smoke"}) || c1.Refs != "WEB-1" || c1.Preconditions != "User exists" {
		t.Fatalf("case 1: %+v", c1)
	}
	c2, ok := got["Accounts > Login / =Formula-looking title"]
	if !ok || c2.Priority != "low" || c2.Type != "regression" || c2.IsAutomated {
		t.Fatalf("case 2: %+v (%v)", c2, ok)
	}
	if c3 := got[" / No section case"]; c3.Priority != "critical" || c3.Type != "other" || c3.SectionID != nil {
		t.Fatalf("case 3: %+v", c3)
	}
	var hist []AuditEntry
	c.do("GET", fmt.Sprintf("/cases/%d/history", c1.ID), nil, 200, &hist)
	if len(hist) != 1 || hist[0].Action != "created" {
		t.Fatalf("history: %+v", hist)
	}

	// Importing again reuses the existing sections.
	c.upload(path, nil, "export.csv", []byte(testrailCSV), 201, &rep)
	if rep.SectionsCreated != 0 || rep.Created != 3 {
		t.Fatalf("re-import: %+v", rep)
	}

	// Semicolon-separated, numbered steps in one cell, into a chosen parent section.
	var parent Section
	c.do("POST", fmt.Sprintf("/projects/%d/sections", p.ID), map[string]any{"name": "Imported"}, 201, &parent)
	semi := "Name;Folder;Steps;Expected Result;Expected\n" +
		"\"Checkout\";Shop;\"1. Add item\n2. Pay\";\"1. Item in cart\n2. Order placed\";\n" +
		"\"Plain steps\";Shop;\"Just do it\";\"It works\";\n"
	c.upload(path, map[string]string{"section_id": fmt.Sprint(parent.ID)}, "cases.csv", []byte(semi), 201, &rep)
	got = casesBySectionPath(t, c, p.ID)
	co := got["Imported > Shop / Checkout"]
	if !reflect.DeepEqual(co.Steps, []Step{{Content: "Add item", Expected: "Item in cart"}, {Content: "Pay", Expected: "Order placed"}}) || co.ExpectedResult != "" {
		t.Fatalf("numbered steps: %+v", co)
	}
	ps := got["Imported > Shop / Plain steps"]
	if !reflect.DeepEqual(ps.Steps, []Step{{Content: "Just do it", Expected: ""}}) || ps.ExpectedResult != "It works" {
		t.Fatalf("plain steps: %+v", ps)
	}

	// Any error blocks the whole import.
	before := len(got)
	broken := "Title,Priority,Section\nGood one,high,X\n,high,X\n"
	c.upload(path, map[string]string{"dry_run": "true"}, "b.csv", []byte(broken), 200, &rep)
	if len(rep.Errors) != 1 || rep.Errors[0].Row != 3 {
		t.Fatalf("errors: %+v", rep.Errors)
	}
	c.upload(path, nil, "b.csv", []byte(broken), 422, &rep)
	if n := len(casesBySectionPath(t, c, p.ID)); n != before {
		t.Fatalf("failed import wrote cases: %d -> %d", before, n)
	}
	c.upload(path, nil, "x.csv", []byte("Name Of Thing,Other\na,b\n"), 422, &rep)
	if !strings.Contains(rep.Errors[0].Message, "Title column") {
		t.Fatalf("missing title column: %+v", rep.Errors)
	}

	// Viewers cannot import.
	_, vc := e.user(t, "imp-viewer@test.local", "viewer")
	c.do("PUT", fmt.Sprintf("/projects/%d/members", p.ID), map[string]any{"user_ids": []int64{}}, 200, nil)
	vc.upload(path, nil, "export.csv", []byte(testrailCSV), 403, nil)
}

const testrailXML = `<?xml version="1.0" encoding="UTF-8"?>
<suite>
  <id>S1</id><name>Master</name>
  <sections>
    <section>
      <name>Checkout</name>
      <cases>
        <case>
          <id>C10</id><title>Pay by card</title><type>Functional</type><priority>Critical</priority>
          <estimate>5m</estimate><references>SHOP-9</references>
          <custom>
            <preconds>Cart has items</preconds>
            <steps_separated>
              <step><index>1</index><content>Enter card</content><expected>Card accepted</expected></step>
              <step><index>2</index><content>Confirm</content><expected>Receipt shown</expected></step>
            </steps_separated>
            <automation_type><id>2</id><value>Automated</value></automation_type>
          </custom>
        </case>
      </cases>
      <sections>
        <section>
          <name>Refunds</name>
          <cases>
            <case><title>Refund an order</title><priority>Low</priority>
              <custom><steps>Open order, click refund</steps><expected>Money returned</expected></custom></case>
          </cases>
        </section>
      </sections>
    </section>
  </sections>
</suite>`

func TestImportTestRailXMLAndExcel(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var p Project
	c.do("POST", "/projects", map[string]string{"name": "Import XML"}, 201, &p)
	path := fmt.Sprintf("/projects/%d/cases/import", p.ID)

	var rep ImportReport
	c.upload(path, nil, "suite.xml", []byte(testrailXML), 201, &rep)
	if rep.Format != "testrail-xml" || rep.Created != 2 || !reflect.DeepEqual(rep.SectionsToCreate, []string{"Checkout", "Checkout > Refunds"}) {
		t.Fatalf("xml: %+v", rep)
	}
	got := casesBySectionPath(t, c, p.ID)
	pay := got["Checkout / Pay by card"]
	if !reflect.DeepEqual(pay.Steps, []Step{{Content: "Enter card", Expected: "Card accepted"}, {Content: "Confirm", Expected: "Receipt shown"}}) ||
		pay.Priority != "critical" || !pay.IsAutomated || pay.Preconditions != "Cart has items" || pay.Estimate != "5m" || pay.Refs != "SHOP-9" {
		t.Fatalf("pay: %+v", pay)
	}
	ref := got["Checkout > Refunds / Refund an order"]
	if !reflect.DeepEqual(ref.Steps, []Step{{Content: "Open order, click refund", Expected: ""}}) || ref.ExpectedResult != "Money returned" || ref.Priority != "low" {
		t.Fatalf("refund: %+v", ref)
	}
	c.upload(path, map[string]string{"dry_run": "true"}, "bad.xml", []byte("<html><body/></html>"), 200, &rep)
	if len(rep.Errors) != 1 {
		t.Fatalf("bad xml: %+v", rep)
	}

	// Excel.
	f := excelize.NewFile()
	rows := [][]any{
		{"Title", "Section", "Priority", "Steps", "Expected Result", "Tags"},
		{"Excel case one", "Sheet > Part", "high", "1. First\n2. Second", "1. A\n2. B", "xl"},
		{"Excel case two", "Sheet", "", "", "Done", ""},
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow("Sheet1", cell, &r); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	c.upload(path, nil, "cases.xlsx", buf.Bytes(), 201, &rep)
	if rep.Format != "xlsx" || rep.Created != 2 {
		t.Fatalf("xlsx: %+v", rep)
	}
	got = casesBySectionPath(t, c, p.ID)
	one := got["Sheet > Part / Excel case one"]
	if !reflect.DeepEqual(one.Steps, []Step{{Content: "First", Expected: "A"}, {Content: "Second", Expected: "B"}}) || one.Priority != "high" || !reflect.DeepEqual(one.Tags, []string{"xl"}) {
		t.Fatalf("xlsx case: %+v", one)
	}
	if two := got["Sheet / Excel case two"]; two.ExpectedResult != "Done" || two.Priority != "medium" {
		t.Fatalf("xlsx case 2: %+v", two)
	}
}

// TestExportImportRoundTrip exports a project's cases and imports them into another
// project; the result must match field for field.
func TestExportImportRoundTrip(t *testing.T) {
	e := newEnv(t)
	c := e.admin
	var src, dst Project
	c.do("POST", "/projects", map[string]string{"name": "Round trip src"}, 201, &src)
	c.do("POST", "/projects", map[string]string{"name": "Round trip dst"}, 201, &dst)
	c.upload(fmt.Sprintf("/projects/%d/cases/import", src.ID), nil, "suite.xml", []byte(testrailXML), 201, nil)
	c.upload(fmt.Sprintf("/projects/%d/cases/import", src.ID), nil, "export.csv", []byte(testrailCSV), 201, nil)
	c.do("POST", fmt.Sprintf("/projects/%d/cases", src.ID), map[string]any{"title": "Tricky, \"quoted\"\nmultiline", "preconditions": "+plus first",
		"steps": []Step{{Content: "Line one\nline two", Expected: ""}, {Content: "", Expected: "only expected"}}, "expected_result": "Overall"}, 201, nil)

	resp, csvData := c.raw("GET", fmt.Sprintf("/projects/%d/cases/export.csv", src.ID))
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/csv") {
		t.Fatalf("export: %d", resp.StatusCode)
	}
	var rep ImportReport
	c.upload(fmt.Sprintf("/projects/%d/cases/import", dst.ID), nil, "roundtrip.csv", csvData, 201, &rep)
	if len(rep.Warnings) != 0 {
		t.Fatalf("warnings: %+v", rep.Warnings)
	}
	a, b := casesBySectionPath(t, c, src.ID), casesBySectionPath(t, c, dst.ID)
	if len(a) != len(b) || len(a) != 6 {
		t.Fatalf("counts %d vs %d", len(a), len(b))
	}
	for k, x := range a {
		y, ok := b[k]
		if !ok {
			t.Fatalf("missing %q after round trip", k)
		}
		if x.Title != y.Title || x.Priority != y.Priority || x.Type != y.Type || x.Preconditions != y.Preconditions ||
			x.ExpectedResult != y.ExpectedResult || x.Refs != y.Refs || x.Estimate != y.Estimate || x.IsAutomated != y.IsAutomated ||
			!reflect.DeepEqual(x.Tags, y.Tags) || !reflect.DeepEqual(x.Steps, y.Steps) {
			t.Fatalf("%q differs:\n src %+v\n dst %+v", k, x, y)
		}
	}
}
