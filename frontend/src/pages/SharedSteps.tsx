import { useState } from 'react'
import { Link, useParams, useSearchParams } from 'react-router-dom'
import { api, can, fmtDateTime, type SharedStep, type Step } from '../api'
import { useAuth } from '../auth'
import StepsEditor from '../components/StepsEditor'
import { StepsTable } from '../components/fields'
import { Empty, ErrorBox, Loading, Modal, PageHeader, useAsync, useSubmit } from '../components/ui'

export default function SharedStepsPage() {
  const { pid } = useParams()
  const { user } = useAuth()
  const [params, setParams] = useSearchParams()
  const list = useAsync(() => api.get<SharedStep[]>(`/projects/${pid}/shared-steps`), [pid])
  const [editing, setEditing] = useState<SharedStep | 'new' | null>(null)
  const openId = Number(params.get('open')) || null

  return (
    <>
      <PageHeader
        title="Shared steps"
        sub="Reusable step sequences. Insert them into test cases; edit them here and every case using them updates."
        actions={can(user, 'tester') && <button className="btn" onClick={() => setEditing('new')}>New shared steps</button>}
      />
      <ErrorBox error={list.error} />
      {!list.data ? <Loading /> : list.data.length === 0 ? (
        <Empty>No shared steps yet. Common sequences like “Sign in as a customer” are good candidates.</Empty>
      ) : (
        <table className="table hover">
          <thead><tr><th>Title</th><th className="num">Steps</th><th className="num">Used by</th><th>Updated</th></tr></thead>
          <tbody>
            {list.data.map((x) => (
              <tr key={x.id} className="clickable" onClick={() => setParams({ open: String(x.id) })}>
                <td><button className="link" onClick={(e) => { e.stopPropagation(); setParams({ open: String(x.id) }) }}>{x.title}</button></td>
                <td className="num">{x.steps.length}</td>
                <td className="num">{x.used_by} case{x.used_by === 1 ? '' : 's'}</td>
                <td className="small muted">{fmtDateTime(x.updated_at)}{x.updated_by_name && ` · ${x.updated_by_name}`}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {openId && !editing && (
        <SharedDetail id={openId} projectId={pid!} onClose={() => setParams({})} onEdit={setEditing} onDeleted={() => { setParams({}); list.reload() }} />
      )}
      {editing && (
        <SharedForm projectId={pid!} initial={editing === 'new' ? null : editing} onClose={() => setEditing(null)}
          onSaved={(x) => { list.reload(); setEditing(null); setParams({ open: String(x.id) }) }} />
      )}
    </>
  )
}

function SharedDetail({ id, projectId, onClose, onEdit, onDeleted }: {
  id: number; projectId: string; onClose: () => void; onEdit: (x: SharedStep) => void; onDeleted: () => void
}) {
  const { user } = useAuth()
  const { data: x, error } = useAsync(() => api.get<SharedStep>(`/shared-steps/${id}`), [id])
  const { busy, error: delErr, submit } = useSubmit()
  const remove = () =>
    confirm(`Delete "${x!.title}"? The ${x!.used_by} case(s) using it keep a copy of its steps.`) &&
    submit(async () => { await api.del(`/shared-steps/${id}`); onDeleted() })
  return (
    <Modal title={x?.title ?? 'Shared steps'} onClose={onClose} wide>
      <ErrorBox error={error || delErr} />
      {!x ? <Loading /> : (
        <>
          {x.description && <p className="pre">{x.description}</p>}
          <StepsTable steps={x.steps} />
          <h4>Used by {x.used_by} case{x.used_by === 1 ? '' : 's'}</h4>
          {x.cases?.length ? (
            <ul className="plain-list">{x.cases.map((c) => <li key={c.id}><Link to={`/projects/${projectId}/cases/${c.id}`}><span className="mono muted">C{c.id}</span> {c.title}</Link></li>)}</ul>
          ) : <p className="muted small">Not used yet. Insert it from a case's step editor.</p>}
          <div className="form-actions">
            {can(user, 'lead') && <button className="btn danger secondary" onClick={remove} disabled={busy}>Delete</button>}
            <span className="spacer" />
            <button className="btn secondary" onClick={onClose}>Close</button>
            {can(user, 'tester') && <button className="btn" onClick={() => onEdit(x)}>Edit</button>}
          </div>
        </>
      )}
    </Modal>
  )
}

function SharedForm({ projectId, initial, onClose, onSaved }: {
  projectId: string; initial: SharedStep | null; onClose: () => void; onSaved: (x: SharedStep) => void
}) {
  const [title, setTitle] = useState(initial?.title ?? '')
  const [description, setDescription] = useState(initial?.description ?? '')
  const [steps, setSteps] = useState<Step[]>(initial?.steps.length ? initial.steps : [{ content: '', expected: '' }])
  const { busy, error, submit } = useSubmit()
  const usedBy = initial?.used_by ?? 0
  const save = () =>
    submit(async () => {
      const body = { title, description, steps }
      onSaved(initial ? await api.patch<SharedStep>(`/shared-steps/${initial.id}`, body) : await api.post<SharedStep>(`/projects/${projectId}/shared-steps`, body))
    })
  return (
    <Modal title={initial ? `Edit ${initial.title}` : 'New shared steps'} onClose={onClose} wide>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        {usedBy > 0 && <div className="notice small">Changes apply to all {usedBy} case{usedBy === 1 ? '' : 's'} using these steps (closed runs keep what was tested).</div>}
        <label>Title<input value={title} onChange={(e) => setTitle(e.target.value)} required autoFocus maxLength={255} placeholder="e.g. Sign in as a customer" /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={2} /></label>
        <StepsEditor steps={steps} onChange={setSteps} />
        <div className="form-actions"><span className="spacer" /><button type="button" className="btn secondary" onClick={onClose}>Cancel</button><button className="btn" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}
