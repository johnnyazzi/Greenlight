import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  api, can, downloadFile, fmtDateTime, RESULT_STATUSES,
  type Milestone, type Result, type ResultStatus, type Run, type Status, type Test, type User,
} from '../api'
import { useAuth } from '../auth'
import {
  Attachments, DefectLinks, Empty, ErrorBox, Loading, Modal, PageHeader, ProgressSummary,
  STATUS_ICON, STATUS_LABEL, StatusBadge, StatusBar, useAsync, useSubmit,
} from '../components/ui'
import { CasePicker } from './Runs'
import { useMembers } from '../components/Members'
import { FieldList, StepsTable, useFields } from '../components/fields'

export default function RunDetailPage() {
  const { pid, rid } = useParams()
  const { user } = useAuth()
  const navigate = useNavigate()
  const canWrite = can(user, 'tester')
  const run = useAsync(() => api.get<Run>(`/runs/${rid}`), [rid])
  const tests = useAsync(() => api.get<Test[]>(`/runs/${rid}/tests`), [rid])
  const users = useMembers(pid)
  const [statusFilter, setStatusFilter] = useState<Status | ''>('')
  const [mine, setMine] = useState(false)
  const [openTest, setOpenTest] = useState<number | null>(null)
  const [editing, setEditing] = useState(false)
  const [editingCases, setEditingCases] = useState(false)

  if (run.error) return <ErrorBox error={run.error} />
  const r = run.data
  if (!r) return <Loading />
  const open = !r.is_completed

  const visible = (tests.data ?? []).filter((t) => (!statusFilter || t.status === statusFilter) && (!mine || t.assigned_to === user!.id))
  const refresh = () => { run.reload(); tests.reload() }
  const idx = openTest === null ? -1 : visible.findIndex((t) => t.id === openTest)

  const close = async () => {
    if (!confirm('Close this run? Closed runs are read-only.')) return
    run.setData(await api.post<Run>(`/runs/${r.id}/close`))
  }
  const remove = async () => {
    if (!confirm('Delete this run and all of its results?')) return
    await api.del(`/runs/${r.id}`)
    navigate(`/projects/${pid}/runs`)
  }

  return (
    <>
      <div className="crumbs">
        <Link to={`/projects/${pid}/runs`}>Test runs</Link>
        {r.plan_id && <> / <Link to={`/projects/${pid}/plans/${r.plan_id}`}>{r.plan_name}</Link></>}
      </div>
      <PageHeader
        title={<>{r.name} {!open && <span className="badge">Closed</span>}</>}
        sub={<>R{r.id}{r.milestone_name && ` · Milestone: ${r.milestone_name}`}{r.assigned_to_name && ` · Assigned to ${r.assigned_to_name}`} · <ProgressSummary stats={r.stats} /></>}
        actions={
          <>
            <button className="btn secondary" onClick={() => downloadFile(`/runs/${r.id}/export.csv`, `run-R${r.id}.csv`)}>Export CSV</button>
            {canWrite && open && <button className="btn secondary" onClick={() => setEditingCases(true)}>Select cases</button>}
            {canWrite && open && <button className="btn secondary" onClick={() => setEditing(true)}>Edit</button>}
            {canWrite && open && <button className="btn" onClick={close}>Close run</button>}
            {can(user, 'lead') && <button className="btn danger secondary" onClick={remove}>Delete</button>}
          </>
        }
      />
      {r.description && <p className="pre">{r.description}</p>}
      <section className="card"><StatusBar stats={r.stats} /></section>

      <div className="filters">
        <div className="seg-control" role="group" aria-label="Filter by status">
          <button className={!statusFilter ? 'active' : ''} onClick={() => setStatusFilter('')}>All {r.stats.total}</button>
          {(['untested', ...RESULT_STATUSES] as Status[]).map((s) => (
            <button key={s} className={statusFilter === s ? 'active' : ''} onClick={() => setStatusFilter(s)}>
              <span aria-hidden="true" className={`ico-${s}`}>{STATUS_ICON[s]}</span> {STATUS_LABEL[s]} {r.stats[s]}
            </button>
          ))}
        </div>
        <label className="check"><input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} /> Assigned to me</label>
      </div>

      <ErrorBox error={tests.error} />
      {!tests.data ? <Loading /> : visible.length === 0 ? <Empty>No tests match.</Empty> : (
        <table className="table hover">
          <thead><tr><th>ID</th><th>Title</th><th>Section</th><th>Priority</th><th>Assigned to</th><th>Status</th></tr></thead>
          <tbody>
            {visible.map((t) => (
              <tr key={t.id} onClick={() => setOpenTest(t.id)} className="clickable">
                <td className="mono">T{t.id}</td>
                <td><button className="link" onClick={(e) => { e.stopPropagation(); setOpenTest(t.id) }}>{t.title}</button></td>
                <td className="muted">{t.section_name ?? '—'}</td>
                <td><span className={`prio prio-${t.priority}`}>{t.priority}</span></td>
                <td>{t.assigned_to_name ?? <span className="muted">—</span>}</td>
                <td><StatusBadge status={t.status} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {openTest !== null && (
        <TestPanel
          key={openTest}
          testId={openTest}
          runOpen={open}
          canWrite={canWrite}
          users={users.data ?? []}
          onClose={() => setOpenTest(null)}
          onChanged={refresh}
          onPrev={idx > 0 ? () => setOpenTest(visible[idx - 1].id) : undefined}
          onNext={idx >= 0 && idx < visible.length - 1 ? () => setOpenTest(visible[idx + 1].id) : undefined}
        />
      )}
      {editing && <RunEditForm run={r} users={users.data ?? []} onClose={() => setEditing(false)} onSaved={(n) => run.setData(n)} />}
      {editingCases && tests.data && (
        <RunCasesForm run={r} current={tests.data.map((t) => t.case_id)} onClose={() => setEditingCases(false)} onSaved={refresh} />
      )}
    </>
  )
}

function TestPanel({ testId, runOpen, canWrite, users, onClose, onChanged, onPrev, onNext }: {
  testId: number; runOpen: boolean; canWrite: boolean; users: User[]; onClose: () => void; onChanged: () => void
  onPrev?: () => void; onNext?: () => void
}) {
  const { config } = useAuth()
  const test = useAsync(() => api.get<Test>(`/tests/${testId}`), [testId])
  const fields = useFields(test.data?.project_id)
  const results = useAsync(() => api.get<Result[]>(`/tests/${testId}/results`), [testId])
  const [status, setStatus] = useState<ResultStatus | null>(null)
  const [comment, setComment] = useState('')
  const [defects, setDefects] = useState('')
  const [version, setVersion] = useState(() => localStorage.getItem('greenlight.version') ?? '')
  const [elapsed, setElapsed] = useState('')
  const [assignee, setAssignee] = useState<number | null>(null)
  const { busy, error, submit } = useSubmit()
  const jira = useSubmit()

  useEffect(() => { if (test.data) setAssignee(test.data.assigned_to) }, [test.data])

  const t = test.data
  const save = () =>
    submit(async () => {
      if (!status) throw new Error('Choose a status')
      localStorage.setItem('greenlight.version', version)
      await api.post(`/tests/${testId}/results`, {
        status, comment, defects: defects.split(','), version, elapsed,
        ...(assignee !== t?.assigned_to ? { assigned_to: assignee ?? 0 } : {}),
      })
      setStatus(null); setComment(''); setDefects(''); setElapsed('')
      results.reload(); test.reload(); onChanged()
    })

  const pushJira = () =>
    jira.submit(async () => {
      const res = await api.post<{ key: string }>(`/tests/${testId}/jira-issue`, { description: comment })
      setDefects((d) => (d ? `${d}, ${res.key}` : res.key))
    })

  return (
    <Modal title={t ? `T${t.id}: ${t.title}` : 'Test'} onClose={onClose} wide>
      <div className="panel-nav">
        <button className="btn small secondary" disabled={!onPrev} onClick={onPrev}>← Previous</button>
        {t && <StatusBadge status={t.status} />}
        {t && (t.case_deleted
          ? <span className="small muted">Case C{t.case_id} was deleted</span>
          : <Link to={`/projects/${t.project_id}/cases/${t.case_id}`} className="small">Open case C{t.case_id}</Link>)}
        <button className="btn small secondary" disabled={!onNext} onClick={onNext}>Next →</button>
      </div>
      {!t ? <Loading /> : (
        <div className="test-case">
          {t.frozen && <p className="muted small">Shown as it was when this run was closed. Later edits to the case are not reflected here.</p>}
          {t.preconditions && <><h4>Preconditions</h4><p className="pre">{t.preconditions}</p></>}
          {fields.data && fields.data.length > 0 && (
            <dl className="inline-fields"><FieldList fields={fields.data} values={t.custom_fields} /></dl>
          )}
          {t.steps && t.steps.length > 0 && <StepsTable steps={t.steps} projectId={t.project_id} />}
          {t.expected_result && <><h4>Expected result</h4><p className="pre">{t.expected_result}</p></>}
          <Attachments entityType="case" entityId={t.case_id} canEdit={false} />
        </div>
      )}

      {canWrite && runOpen && (
        <form className="result-form" onSubmit={(e) => { e.preventDefault(); save() }}>
          <h4>Add result</h4>
          <ErrorBox error={error} />
          <div className="status-buttons" role="radiogroup" aria-label="Result status">
            {RESULT_STATUSES.map((s) => (
              <button type="button" key={s} role="radio" aria-checked={status === s} className={`status-btn status-${s} ${status === s ? 'on' : ''}`} onClick={() => setStatus(s)}>
                <span aria-hidden="true">{STATUS_ICON[s]}</span> {STATUS_LABEL[s]}
              </button>
            ))}
          </div>
          <label>Comment<textarea value={comment} onChange={(e) => setComment(e.target.value)} rows={3} placeholder="What happened? Steps to reproduce, environment…" /></label>
          <div className="form-row">
            <label>Defects
              <span className="input-with-btn">
                <input value={defects} onChange={(e) => setDefects(e.target.value)} placeholder="e.g. WEB-123, WEB-124" />
                {config?.jira_push_enabled && (
                  <button type="button" className="btn small secondary" onClick={pushJira} disabled={jira.busy}>{jira.busy ? '…' : 'Push to Jira'}</button>
                )}
              </span>
            </label>
            <label>Version / build<input value={version} onChange={(e) => setVersion(e.target.value)} /></label>
            <label>Elapsed<input value={elapsed} onChange={(e) => setElapsed(e.target.value)} placeholder="e.g. 3m" /></label>
            <label>Assign to
              <select value={assignee ?? 0} onChange={(e) => setAssignee(Number(e.target.value) || null)}>
                <option value={0}>(Nobody)</option>
                {users.filter((u) => u.is_active && u.role !== 'viewer').map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
              </select>
            </label>
          </div>
          <ErrorBox error={jira.error} />
          <div className="form-actions">
            <span className="spacer" />
            <button className="btn" disabled={busy || !status}>{busy ? 'Saving…' : 'Save result'}</button>
            {onNext && <button type="button" className="btn secondary" disabled={busy || !status} onClick={async () => { if (await save()) onNext() }}>Save &amp; next</button>}
          </div>
        </form>
      )}

      <h4>Results</h4>
      {!results.data ? <Loading /> : results.data.length === 0 ? <p className="muted">No results yet.</p> : (
        <ul className="results">
          {results.data.map((x) => (
            <li key={x.id}>
              <div className="row-head">
                <span><StatusBadge status={x.status} /> <b>{x.created_by_name}</b></span>
                <span className="muted small">{fmtDateTime(x.created_at)}</span>
              </div>
              {x.comment && <p className="pre">{x.comment}</p>}
              <div className="small muted">
                {x.defects.length > 0 && <>Defects: <DefectLinks defects={x.defects} /> </>}
                {x.version && <> · Version {x.version}</>}
                {x.elapsed && <> · Elapsed {x.elapsed}</>}
              </div>
              <Attachments entityType="result" entityId={x.id} canEdit={canWrite && runOpen} />
            </li>
          ))}
        </ul>
      )}
    </Modal>
  )
}

function RunEditForm({ run, users, onClose, onSaved }: { run: Run; users: User[]; onClose: () => void; onSaved: (r: Run) => void }) {
  const [name, setName] = useState(run.name)
  const [description, setDescription] = useState(run.description)
  const [milestone, setMilestone] = useState(run.milestone_id ?? 0)
  const [assignee, setAssignee] = useState(run.assigned_to ?? 0)
  const milestones = useAsync(() => api.get<Milestone[]>(`/projects/${run.project_id}/milestones`), [run.project_id])
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      onSaved(await api.patch<Run>(`/runs/${run.id}`, { name, description, milestone_id: milestone, assigned_to: assignee }))
      onClose()
    })
  return (
    <Modal title="Edit run" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={3} /></label>
        <label>Milestone
          <select value={milestone} onChange={(e) => setMilestone(Number(e.target.value))}>
            <option value={0}>(None)</option>
            {milestones.data?.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </label>
        <label>Assigned to
          <select value={assignee} onChange={(e) => setAssignee(Number(e.target.value))}>
            <option value={0}>(Nobody)</option>
            {users.filter((u) => u.role !== 'viewer').map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
          </select>
        </label>
        <div className="form-actions"><span className="spacer" /><button type="button" className="btn secondary" onClick={onClose}>Cancel</button><button className="btn" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}

function RunCasesForm({ run, current, onClose, onSaved }: { run: Run; current: number[]; onClose: () => void; onSaved: () => void }) {
  const [selected, setSelected] = useState(new Set(current))
  const { busy, error, submit } = useSubmit()
  const removed = current.filter((id) => !selected.has(id)).length
  const save = () =>
    submit(async () => {
      if (removed && !confirm(`${removed} case(s) will be removed from the run along with their results. Continue?`)) return
      await api.put(`/runs/${run.id}/cases`, { case_ids: [...selected] })
      onSaved()
      onClose()
    })
  return (
    <Modal title="Select cases for this run" onClose={onClose} wide>
      <ErrorBox error={error} />
      <CasePicker projectId={run.project_id} selected={selected} onChange={setSelected} />
      <div className="form-actions">
        <span className="muted small">{selected.size} selected{removed ? ` · ${removed} to remove` : ''}</span>
        <span className="spacer" />
        <button className="btn secondary" onClick={onClose}>Cancel</button>
        <button className="btn" onClick={save} disabled={busy || selected.size === 0}>Save</button>
      </div>
    </Modal>
  )
}
