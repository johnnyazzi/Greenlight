import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, can, fmtDate, PRIORITIES, type Dashboard } from '../api'
import { useAuth } from '../auth'
import MembersDialog from '../components/Members'
import { ActivityChart, TesterChart } from '../components/charts'
import { Empty, ErrorBox, Loading, PageHeader, ProgressSummary, StatusBar, useAsync } from '../components/ui'

export default function DashboardPage() {
  const { pid } = useParams()
  const [days, setDays] = useState(14)
  const [members, setMembers] = useState(false)
  const { user } = useAuth()
  const { data: d, error } = useAsync(() => api.get<Dashboard>(`/projects/${pid}/dashboard?days=${days}`), [pid, days])

  if (error) return <ErrorBox error={error} />
  if (!d) return <Loading />
  const totalCases = Object.values(d.cases_by_priority).reduce((a, b) => a + b, 0)

  return (
    <>
      <PageHeader
        title={d.project.name}
        sub={d.project.description}
        actions={
          <>
          {can(user, 'lead') && <button className="btn secondary" onClick={() => setMembers(true)}>Members</button>}
          <label className="inline">
            Period
            <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
              <option value={7}>Last 7 days</option>
              <option value={14}>Last 14 days</option>
              <option value={30}>Last 30 days</option>
              <option value={90}>Last 90 days</option>
            </select>
          </label>
          </>
        }
      />
      {members && <MembersDialog projectId={d.project.id} projectName={d.project.name} onClose={() => setMembers(false)} />}

      <div className="tiles">
        <Tile label="Test cases" value={totalCases} to={`/projects/${pid}/cases`} sub={`${d.automated_cases} automated`} />
        <Tile label="Active runs" value={d.open_runs.length} to={`/projects/${pid}/runs`} sub={`${d.open_run_stats.total} tests`} />
        <Tile label="Pass rate (active runs)" value={`${d.open_run_stats.pass_rate}%`} sub={`${d.open_run_stats.passed} of ${d.open_run_stats.total} passed`} />
        <Tile label="Failures to triage" value={d.open_run_stats.failed + d.open_run_stats.blocked} sub={`${d.open_run_stats.failed} failed · ${d.open_run_stats.blocked} blocked`} />
      </div>

      <section className="card">
        <h2>Active runs — combined status</h2>
        {d.open_run_stats.total ? <StatusBar stats={d.open_run_stats} /> : <Empty>No active runs. <Link to={`/projects/${pid}/runs`}>Start a test run</Link></Empty>}
      </section>

      <div className="grid-2">
        <section className="card"><ActivityChart data={d.activity} /></section>
        <section className="card"><TesterChart testers={d.testers} /></section>
      </div>

      <div className="grid-2">
        <section className="card">
          <h2>Active runs</h2>
          {d.open_runs.length === 0 && <div className="muted small">None</div>}
          {d.open_runs.slice(0, 8).map((r) => (
            <div key={r.id} className="list-row">
              <div className="row-head">
                <Link to={`/projects/${pid}/runs/${r.id}`}>{r.name}</Link>
                <ProgressSummary stats={r.stats} />
              </div>
              <StatusBar stats={r.stats} legend={false} />
            </div>
          ))}
        </section>
        <section className="card">
          <h2>Open milestones</h2>
          {d.milestones.length === 0 && <div className="muted small">None</div>}
          {d.milestones.map((m) => (
            <div key={m.id} className="list-row">
              <div className="row-head">
                <Link to={`/projects/${pid}/milestones`}>{m.name}</Link>
                <span className={`small ${m.due_date && new Date(m.due_date) < new Date() ? 'overdue' : 'muted'}`}>
                  {m.due_date ? `Due ${fmtDate(m.due_date)}` : 'No due date'}
                </span>
              </div>
              <StatusBar stats={m.stats} legend={false} />
            </div>
          ))}
        </section>
      </div>

      <section className="card">
        <h2>Test cases by priority</h2>
        <table className="table compact">
          <thead><tr>{PRIORITIES.map((p) => <th key={p} className="num cap">{p}</th>)}<th className="num">Total</th></tr></thead>
          <tbody><tr>{PRIORITIES.map((p) => <td key={p} className="num">{d.cases_by_priority[p] ?? 0}</td>)}<td className="num">{totalCases}</td></tr></tbody>
        </table>
      </section>
    </>
  )
}

function Tile({ label, value, sub, to }: { label: string; value: number | string; sub?: string; to?: string }) {
  const body = (
    <>
      <div className="tile-label">{label}</div>
      <div className="tile-value">{value}</div>
      {sub && <div className="muted small">{sub}</div>}
    </>
  )
  return to ? <Link to={to} className="card tile">{body}</Link> : <div className="card tile">{body}</div>
}
