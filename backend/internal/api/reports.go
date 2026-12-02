package api

import (
	"net/http"
	"sort"
	"time"
)

type DayActivity struct {
	Date    string `json:"date"` // YYYY-MM-DD
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Blocked int    `json:"blocked"`
	Retest  int    `json:"retest"`
	Skipped int    `json:"skipped"`
}

type TesterActivity struct {
	UserID  *int64 `json:"user_id"`
	Name    string `json:"name"`
	Total   int    `json:"total"`
	Passed  int    `json:"passed"`
	Failed  int    `json:"failed"`
	Blocked int    `json:"blocked"`
	Retest  int    `json:"retest"`
	Skipped int    `json:"skipped"`
}

type Dashboard struct {
	Project        Project          `json:"project"`
	Days           int              `json:"days"`
	OpenRunStats   Stats            `json:"open_run_stats"`
	OpenRuns       []Run            `json:"open_runs"`
	Milestones     []Milestone      `json:"milestones"`
	Activity       []DayActivity    `json:"activity"`
	Testers        []TesterActivity `json:"testers"`
	CasesByPrio    map[string]int   `json:"cases_by_priority"`
	CasesByType    map[string]int   `json:"cases_by_type"`
	AutomatedCases int              `json:"automated_cases"`
}

// projectDashboard gathers everything the project overview page shows.
func (s *Server) projectDashboard(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	p, err := s.loadProject(ctx, pid)
	if err != nil {
		return err
	}
	days := 14
	if v := queryInt(r, "days"); v != nil && *v >= 1 && *v <= 180 {
		days = int(*v)
	}
	d := Dashboard{Project: p, Days: days, CasesByPrio: map[string]int{}, CasesByType: map[string]int{}}

	if d.OpenRuns, err = s.queryRuns(ctx, "r.project_id = ? AND r.is_completed = ?", pid, false); err != nil {
		return err
	}
	for _, run := range d.OpenRuns {
		d.OpenRunStats.merge(run.Stats)
	}
	d.OpenRunStats.finish()

	if d.Milestones, err = s.queryMilestones(ctx, "project_id = ? AND is_completed = ?", pid, false); err != nil {
		return err
	}

	// Results per day, by status.
	today := time.Now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, -(days - 1))
	byDay := map[string]*DayActivity{}
	for i := 0; i < days; i++ {
		day := since.AddDate(0, 0, i).Format("2006-01-02")
		d.Activity = append(d.Activity, DayActivity{Date: day})
	}
	for i := range d.Activity {
		byDay[d.Activity[i].Date] = &d.Activity[i]
	}
	rows, err := s.db.Query(ctx, `SELECT CAST(x.created_at AS DATE), x.status, COUNT(*)
		FROM results x JOIN tests t ON t.id = x.test_id JOIN test_runs r ON r.id = t.run_id
		WHERE r.project_id = ? AND x.created_at >= ?
		GROUP BY CAST(x.created_at AS DATE), x.status`, pid, since)
	if err != nil {
		return err
	}
	for rows.Next() {
		var day time.Time
		var status string
		var n int
		if err := rows.Scan(&day, &status, &n); err != nil {
			rows.Close()
			return err
		}
		if a := byDay[day.Format("2006-01-02")]; a != nil {
			switch status {
			case StatusPassed:
				a.Passed += n
			case StatusFailed:
				a.Failed += n
			case StatusBlocked:
				a.Blocked += n
			case StatusRetest:
				a.Retest += n
			case StatusSkipped:
				a.Skipped += n
			}
		}
	}
	rows.Close()

	// Results per tester over the same window.
	rows, err = s.db.Query(ctx, `SELECT x.created_by, u.name, x.status, COUNT(*)
		FROM results x JOIN tests t ON t.id = x.test_id JOIN test_runs r ON r.id = t.run_id
		LEFT JOIN users u ON u.id = x.created_by
		WHERE r.project_id = ? AND x.created_at >= ?
		GROUP BY x.created_by, u.name, x.status`, pid, since)
	if err != nil {
		return err
	}
	byUser := map[int64]*TesterActivity{}
	var order []int64
	for rows.Next() {
		var uid *int64
		var name *string
		var status string
		var n int
		if err := rows.Scan(&uid, &name, &status, &n); err != nil {
			rows.Close()
			return err
		}
		key := int64(0)
		if uid != nil {
			key = *uid
		}
		ta := byUser[key]
		if ta == nil {
			ta = &TesterActivity{UserID: uid, Name: "Unknown"}
			if name != nil {
				ta.Name = *name
			}
			byUser[key] = ta
			order = append(order, key)
		}
		ta.Total += n
		switch status {
		case StatusPassed:
			ta.Passed += n
		case StatusFailed:
			ta.Failed += n
		case StatusBlocked:
			ta.Blocked += n
		case StatusRetest:
			ta.Retest += n
		case StatusSkipped:
			ta.Skipped += n
		}
	}
	rows.Close()
	d.Testers = []TesterActivity{}
	for _, k := range order {
		d.Testers = append(d.Testers, *byUser[k])
	}
	sort.SliceStable(d.Testers, func(i, j int) bool { return d.Testers[i].Total > d.Testers[j].Total })

	// Case composition.
	rows, err = s.db.Query(ctx, `SELECT priority, case_type, is_automated, COUNT(*) FROM test_cases
		WHERE project_id = ? AND is_deleted = ? GROUP BY priority, case_type, is_automated`, pid, false)
	if err != nil {
		return err
	}
	for rows.Next() {
		var prio, typ string
		var auto bool
		var n int
		if err := rows.Scan(&prio, &typ, &auto, &n); err != nil {
			rows.Close()
			return err
		}
		d.CasesByPrio[prio] += n
		d.CasesByType[typ] += n
		if auto {
			d.AutomatedCases += n
		}
	}
	rows.Close()

	writeJSON(w, 200, d)
	return nil
}
