import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api, can, fmtDate, type Case, type Milestone, type Plan, type Run, type Section } from '../api'
import { useAuth } from '../auth'
import { sectionOptions } from '../components/CaseEditor'
import { useMembers } from '../components/Members'
import { Empty, ErrorBox, Loading, Modal, PageHeader, ProgressSummary, StatusBar, useAsync, useSubmit } from '../components/ui'

export default function RunsPage() {
  const { pid } = useParams()
  const { user } = useAuth()
  const [params, setParams] = useSearchParams()
  const [tab, setTab] = useState<'open' | 'completed'>('open')
  const runs = useAsync(() => api.get<Run[]>(`/projects/${pid}/runs?status=${tab}`), [pid, tab])
  const creating = params.get('new') === '1'
  const preselected = params.get('cases')?.split(',').map(Number).filter(Boolean)

  return (
    <>
      <PageHeader
        title="Test runs"
        actions={can(user, 'tester') && <button className="btn" onClick={() => setParams({ new: '1' })}>New run</button>}
      />
      <div className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'open'} className={tab === 'open' ? 'active' : ''} onClick={() => setTab('open')}>Active</button>
        <button role="tab" aria-selected={tab === 'completed'} className={tab === 'completed' ? 'active' : ''} onClick={() => setTab('completed')}>Completed</button>
      </div>
      <ErrorBox error={runs.error} />
      {!runs.data ? <Loading /> : runs.data.length === 0 ? (
        <Empty>{tab === 'open' ? 'No active runs.' : 'No completed runs yet.'}</Empty>
      ) : (
        <RunList runs={runs.data} projectId={pid!} />
      )}
      {creating && (
        <RunForm
          projectId={Number(pid)}
          preselected={preselected}
          onClose={() => setParams({})}
        />
      )}
    </>
  )
}

export function RunList({ runs, projectId }: { runs: Run[]; projectId: string }) {
  return (
    <div className="card">
      {runs.map((r) => (
        <div key={r.id} className="list-row">
          <div className="row-head">
            <div>
              <Link to={`/projects/${projectId}/runs/${r.id}`} className="strong">{r.name}</Link>
              <span className="muted small"> · R{r.id}</span>
              {r.plan_name && <span className="muted small"> · Plan: <Link to={`/projects/${projectId}/plans/${r.plan_id}`}>{r.plan_name}</Link></span>}
              {r.milestone_name && <span className="muted small"> · Milestone: {r.milestone_name}</span>}
              {r.assigned_to_name && <span className="muted small"> · Assigned to {r.assigned_to_name}</span>}
            </div>
            <div className="right">
              <ProgressSummary stats={r.stats} />
              <div className="muted small">{r.is_completed ? `Closed ${fmtDate(r.completed_at)}` : `Created ${fmtDate(r.created_at)}`}</div>
            </div>
          </div>
          <StatusBar stats={r.stats} legend={false} />
        </div>
      ))}
    </div>
  )
}

/** Create a run (optionally inside a plan). */
export function RunForm({ projectId, planId, preselected, onClose, onCreated }: {
  projectId: number; planId?: number; preselected?: number[]; onClose: () => void; onCreated?: (r: Run) => void
}) {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [milestoneId, setMilestoneId] = useState<number>(0)
  const [plan, setPlan] = useState<number>(planId ?? 0)
  const [assignee, setAssignee] = useState<number>(0)
  const [mode, setMode] = useState<'all' | 'select'>(preselected?.length ? 'select' : 'all')
  const [selected, setSelected] = useState<Set<number>>(new Set(preselected))
  const { busy, error, submit } = useSubmit()

  const milestones = useAsync(() => api.get<Milestone[]>(`/projects/${projectId}/milestones`), [projectId])
  const plans = useAsync(() => api.get<Plan[]>(`/projects/${projectId}/plans`), [projectId])
  const users = useMembers(projectId)

  const save = () =>
    submit(async () => {
      const run = await api.post<Run>(`/projects/${projectId}/runs`, {
        name, description, milestone_id: milestoneId, plan_id: plan, assigned_to: assignee,
        include_all: mode === 'all', case_ids: mode === 'select' ? [...selected] : [],
      })
      if (onCreated) {
        onCreated(run)
        onClose()
      } else navigate(`/projects/${projectId}/runs/${run.id}`)
    })

  return (
    <Modal title="New test run" onClose={onClose} wide>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus placeholder="e.g. Release 2.3 – Chrome" /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={2} /></label>
        <div className="form-row">
          {!planId && (
            <label>Test plan
              <select value={plan} onChange={(e) => setPlan(Number(e.target.value))}>
                <option value={0}>(None)</option>
                {plans.data?.filter((p) => !p.is_completed).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </label>
          )}
          <label>Milestone
            <select value={milestoneId} onChange={(e) => setMilestoneId(Number(e.target.value))}>
              <option value={0}>{plan ? '(Same as plan)' : '(None)'}</option>
              {milestones.data?.filter((m) => !m.is_completed).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
            </select>
          </label>
          <label>Assign to
            <select value={assignee} onChange={(e) => setAssignee(Number(e.target.value))}>
              <option value={0}>(Nobody)</option>
              {users.data?.filter((u) => u.is_active && u.role !== 'viewer').map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
            </select>
          </label>
        </div>
        <fieldset>
          <legend>Test cases</legend>
          <label className="check"><input type="radio" checked={mode === 'all'} onChange={() => setMode('all')} /> Include all test cases</label>
          <label className="check"><input type="radio" checked={mode === 'select'} onChange={() => setMode('select')} /> Select specific cases {mode === 'select' && `(${selected.size} selected)`}</label>
          {mode === 'select' && <CasePicker projectId={projectId} selected={selected} onChange={setSelected} />}
        </fieldset>
        <div className="form-actions">
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy || (mode === 'select' && selected.size === 0)}>{busy ? 'Creating…' : 'Create run'}</button>
        </div>
      </form>
    </Modal>
  )
}

/** Case checklist grouped by section, with per-section select-all. */
export function CasePicker({ projectId, selected, onChange }: { projectId: number; selected: Set<number>; onChange: (s: Set<number>) => void }) {
  const cases = useAsync(() => api.get<Case[]>(`/projects/${projectId}/cases?summary=true`), [projectId])
  const sections = useAsync(() => api.get<Section[]>(`/projects/${projectId}/sections`), [projectId])
  const [filter, setFilter] = useState('')

  const groups = useMemo(() => {
    if (!cases.data || !sections.data) return []
    const f = filter.toLowerCase()
    const list = cases.data.filter((c) => !f || c.title.toLowerCase().includes(f) || `c${c.id}` === f)
    const opts = [...sectionOptions(sections.data), { id: 0, label: 'No section', depth: 0 }]
    return opts
      .map((o) => ({ ...o, cases: list.filter((c) => (c.section_id ?? 0) === o.id) }))
      .filter((g) => g.cases.length)
  }, [cases.data, sections.data, filter])

  if (!cases.data || !sections.data) return <Loading />
  const setMany = (ids: number[], on: boolean) => {
    const next = new Set(selected)
    ids.forEach((id) => (on ? next.add(id) : next.delete(id)))
    onChange(next)
  }
  return (
    <div className="picker">
      <input type="search" placeholder="Filter cases…" value={filter} onChange={(e) => setFilter(e.target.value)} aria-label="Filter cases" />
      <div className="picker-list">
        {groups.map((g) => {
          const ids = g.cases.map((c) => c.id)
          const all = ids.every((id) => selected.has(id))
          return (
            <div key={g.id} style={{ marginLeft: g.depth * 16 }}>
              <label className="check group-row"><input type="checkbox" checked={all} onChange={() => setMany(ids, !all)} /> {g.label} <span className="muted small">({ids.length})</span></label>
              {g.cases.map((c) => (
                <label key={c.id} className="check picker-item">
                  <input type="checkbox" checked={selected.has(c.id)} onChange={() => setMany([c.id], !selected.has(c.id))} />
                  <span className="mono muted">C{c.id}</span> {c.title}
                </label>
              ))}
            </div>
          )
        })}
      </div>
    </div>
  )
}
