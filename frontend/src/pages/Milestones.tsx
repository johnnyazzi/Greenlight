import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { api, can, fmtDate, type Milestone, type Plan } from '../api'
import { useAuth } from '../auth'
import { Empty, ErrorBox, Loading, Modal, PageHeader, ProgressSummary, StatusBar, useAsync, useSubmit } from '../components/ui'

export default function MilestonesPage() {
  const { pid } = useParams()
  const { user } = useAuth()
  const isLead = can(user, 'lead')
  const milestones = useAsync(() => api.get<Milestone[]>(`/projects/${pid}/milestones`), [pid])
  const plans = useAsync(() => api.get<Plan[]>(`/projects/${pid}/plans`), [pid])
  const [msForm, setMsForm] = useState<Milestone | 'new' | null>(null)
  const [planForm, setPlanForm] = useState<Plan | 'new' | null>(null)

  return (
    <>
      <PageHeader title="Milestones & test plans" />
      <ErrorBox error={milestones.error || plans.error} />

      <section className="card">
        <div className="row-head">
          <h2>Milestones</h2>
          {isLead && <button className="btn small" onClick={() => setMsForm('new')}>New milestone</button>}
        </div>
        {!milestones.data ? <Loading /> : milestones.data.length === 0 ? <Empty>No milestones. Use them for releases or sprints.</Empty> : (
          milestones.data.map((m) => {
            const overdue = !m.is_completed && m.due_date && new Date(m.due_date) < new Date()
            return (
              <div key={m.id} className={`list-row ${m.is_completed ? 'done' : ''}`}>
                <div className="row-head">
                  <div>
                    <span className="strong">{m.name}</span>
                    {m.is_completed && <span className="badge">Completed {fmtDate(m.completed_at)}</span>}
                    <span className={`small ${overdue ? 'overdue' : 'muted'}`}> · {m.due_date ? `Due ${fmtDate(m.due_date)}${overdue ? ' (overdue)' : ''}` : 'No due date'}</span>
                    <span className="muted small"> · {m.run_count} runs</span>
                  </div>
                  <div className="right">
                    <ProgressSummary stats={m.stats} />
                    {isLead && <button className="link small" onClick={() => setMsForm(m)}>Edit</button>}
                  </div>
                </div>
                {m.description && <p className="muted small">{m.description}</p>}
                <StatusBar stats={m.stats} legend={false} />
              </div>
            )
          })
        )}
      </section>

      <section className="card">
        <div className="row-head">
          <h2>Test plans</h2>
          {isLead && <button className="btn small" onClick={() => setPlanForm('new')}>New test plan</button>}
        </div>
        <p className="muted small">A test plan groups several runs, for example one per browser or environment.</p>
        {!plans.data ? <Loading /> : plans.data.length === 0 ? <Empty>No test plans.</Empty> : (
          plans.data.map((p) => (
            <div key={p.id} className={`list-row ${p.is_completed ? 'done' : ''}`}>
              <div className="row-head">
                <div>
                  <Link to={`/projects/${pid}/plans/${p.id}`} className="strong">{p.name}</Link>
                  {p.is_completed && <span className="badge">Closed</span>}
                  {p.milestone_name && <span className="muted small"> · {p.milestone_name}</span>}
                  <span className="muted small"> · {p.run_count} runs</span>
                </div>
                <ProgressSummary stats={p.stats} />
              </div>
              <StatusBar stats={p.stats} legend={false} />
            </div>
          ))
        )}
      </section>

      {msForm && <MilestoneForm projectId={pid!} milestone={msForm === 'new' ? null : msForm} onClose={() => setMsForm(null)} onSaved={() => { milestones.reload(); plans.reload() }} />}
      {planForm && <PlanForm projectId={pid!} plan={planForm === 'new' ? null : planForm} milestones={milestones.data ?? []} onClose={() => setPlanForm(null)} onSaved={plans.reload} />}
    </>
  )
}

function MilestoneForm({ projectId, milestone, onClose, onSaved }: { projectId: string; milestone: Milestone | null; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(milestone?.name ?? '')
  const [description, setDescription] = useState(milestone?.description ?? '')
  const [due, setDue] = useState(milestone?.due_date?.slice(0, 10) ?? '')
  const [done, setDone] = useState(milestone?.is_completed ?? false)
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      if (milestone) await api.patch(`/milestones/${milestone.id}`, { name, description, due_date: due, is_completed: done })
      else await api.post(`/projects/${projectId}/milestones`, { name, description, due_date: due })
      onSaved()
      onClose()
    })
  const remove = () =>
    confirm('Delete this milestone? Runs and plans in it are kept.') &&
    submit(async () => { await api.del(`/milestones/${milestone!.id}`); onSaved(); onClose() })
  return (
    <Modal title={milestone ? 'Edit milestone' : 'New milestone'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus placeholder="e.g. Release 2.3" /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={2} /></label>
        <label>Due date<input type="date" value={due} onChange={(e) => setDue(e.target.value)} /></label>
        {milestone && <label className="check"><input type="checkbox" checked={done} onChange={(e) => setDone(e.target.checked)} /> Completed</label>}
        <div className="form-actions">
          {milestone && <button type="button" className="btn danger" onClick={remove}>Delete</button>}
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy}>Save</button>
        </div>
      </form>
    </Modal>
  )
}

export function PlanForm({ projectId, plan, milestones, onClose, onSaved }: {
  projectId: string; plan: Plan | null; milestones: Milestone[]; onClose: () => void; onSaved: () => void
}) {
  const [name, setName] = useState(plan?.name ?? '')
  const [description, setDescription] = useState(plan?.description ?? '')
  const [milestone, setMilestone] = useState(plan?.milestone_id ?? 0)
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      if (plan) await api.patch(`/plans/${plan.id}`, { name, description, milestone_id: milestone })
      else await api.post(`/projects/${projectId}/plans`, { name, description, milestone_id: milestone })
      onSaved()
      onClose()
    })
  return (
    <Modal title={plan ? 'Edit test plan' : 'New test plan'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={2} /></label>
        <label>Milestone
          <select value={milestone} onChange={(e) => setMilestone(Number(e.target.value))}>
            <option value={0}>(None)</option>
            {milestones.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </label>
        <div className="form-actions"><span className="spacer" /><button type="button" className="btn secondary" onClick={onClose}>Cancel</button><button className="btn" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}
