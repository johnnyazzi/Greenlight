import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, can, type Milestone, type Plan } from '../api'
import { useAuth } from '../auth'
import { Empty, ErrorBox, Loading, PageHeader, ProgressSummary, StatusBar, useAsync } from '../components/ui'
import { PlanForm } from './Milestones'
import { RunForm, RunList } from './Runs'

export default function PlanDetailPage() {
  const { pid, planId } = useParams()
  const { user } = useAuth()
  const navigate = useNavigate()
  const plan = useAsync(() => api.get<Plan>(`/plans/${planId}`), [planId])
  const milestones = useAsync(() => api.get<Milestone[]>(`/projects/${pid}/milestones`), [pid])
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState(false)

  if (plan.error) return <ErrorBox error={plan.error} />
  const p = plan.data
  if (!p) return <Loading />
  const isLead = can(user, 'lead')

  const close = async () => {
    if (!confirm('Close this plan and all of its runs?')) return
    await api.patch(`/plans/${p.id}`, { is_completed: true })
    plan.reload()
  }
  const remove = async () => {
    if (!confirm('Delete this plan and ALL of its runs and results?')) return
    await api.del(`/plans/${p.id}`)
    navigate(`/projects/${pid}/milestones`)
  }

  return (
    <>
      <div className="crumbs"><Link to={`/projects/${pid}/milestones`}>Milestones &amp; plans</Link></div>
      <PageHeader
        title={<>{p.name} {p.is_completed && <span className="badge">Closed</span>}</>}
        sub={<>{p.milestone_name && `Milestone: ${p.milestone_name} · `}<ProgressSummary stats={p.stats} /></>}
        actions={
          <>
            {!p.is_completed && can(user, 'tester') && <button className="btn" onClick={() => setAdding(true)}>Add run</button>}
            {isLead && !p.is_completed && <button className="btn secondary" onClick={() => setEditing(true)}>Edit</button>}
            {isLead && !p.is_completed && <button className="btn secondary" onClick={close}>Close plan</button>}
            {isLead && <button className="btn danger secondary" onClick={remove}>Delete</button>}
          </>
        }
      />
      {p.description && <p className="pre">{p.description}</p>}
      <section className="card"><StatusBar stats={p.stats} /></section>
      {p.runs?.length ? <RunList runs={p.runs} projectId={pid!} /> : <Empty>No runs in this plan yet.</Empty>}
      {adding && <RunForm projectId={Number(pid)} planId={p.id} onClose={() => setAdding(false)} onCreated={() => plan.reload()} />}
      {editing && <PlanForm projectId={pid!} plan={p} milestones={milestones.data ?? []} onClose={() => setEditing(false)} onSaved={plan.reload} />}
    </>
  )
}
