import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, can, fmtDateTime, type AuditEntry, type Case, type Result, type Section } from '../api'
import { useAuth } from '../auth'
import CaseEditor from '../components/CaseEditor'
import { Attachments, DefectLinks, ErrorBox, Loading, PageHeader, StatusBadge, useAsync } from '../components/ui'

export default function CaseDetailPage() {
  const { pid, cid } = useParams()
  const { user } = useAuth()
  const navigate = useNavigate()
  const canWrite = can(user, 'tester')
  const kase = useAsync(() => api.get<Case>(`/cases/${cid}`), [cid])
  const sections = useAsync(() => api.get<Section[]>(`/projects/${pid}/sections`), [pid])
  const [tab, setTab] = useState<'results' | 'history'>('results')
  const [editing, setEditing] = useState(false)

  if (kase.error) return <ErrorBox error={kase.error} />
  const c = kase.data
  if (!c) return <Loading />
  const section = sections.data?.find((s) => s.id === c.section_id)

  const remove = async () => {
    if (!confirm(`Delete C${c.id}? Results in past runs are kept.`)) return
    await api.del(`/cases/${c.id}`)
    navigate(`/projects/${pid}/cases`)
  }

  return (
    <>
      <div className="crumbs"><Link to={`/projects/${pid}/cases`}>Test cases</Link> / {section?.name ?? 'No section'}</div>
      <PageHeader
        title={<><span className="mono muted">C{c.id}</span> {c.title}</>}
        sub={c.is_deleted ? <span className="error-text">This case has been deleted.</span> : `Last updated ${fmtDateTime(c.updated_at)}${c.updated_by_name ? ` by ${c.updated_by_name}` : ''}`}
        actions={canWrite && !c.is_deleted && (
          <>
            <button className="btn danger secondary" onClick={remove}>Delete</button>
            <button className="btn" onClick={() => setEditing(true)}>Edit</button>
          </>
        )}
      />

      <div className="split">
        <div className="grow">
          {c.preconditions && <section className="card"><h3>Preconditions</h3><p className="pre">{c.preconditions}</p></section>}
          <section className="card">
            <h3>Steps</h3>
            {c.steps.length === 0 ? <p className="muted">No steps.</p> : (
              <table className="table steps-table">
                <thead><tr><th>#</th><th>Action</th><th>Expected result</th></tr></thead>
                <tbody>{c.steps.map((s, i) => <tr key={i}><td>{i + 1}</td><td className="pre">{s.content}</td><td className="pre">{s.expected}</td></tr>)}</tbody>
              </table>
            )}
            {c.expected_result && <><h3>Overall expected result</h3><p className="pre">{c.expected_result}</p></>}
          </section>
          <section className="card">
            <h3>Attachments</h3>
            <Attachments entityType="case" entityId={c.id} canEdit={canWrite && !c.is_deleted} />
          </section>
          <section className="card">
            <div className="tabs" role="tablist">
              <button role="tab" aria-selected={tab === 'results'} className={tab === 'results' ? 'active' : ''} onClick={() => setTab('results')}>Results across runs</button>
              <button role="tab" aria-selected={tab === 'history'} className={tab === 'history' ? 'active' : ''} onClick={() => setTab('history')}>Change history</button>
            </div>
            {tab === 'results' ? <CaseResults caseId={c.id} projectId={pid!} /> : <CaseHistory caseId={c.id} />}
          </section>
        </div>
        <aside className="card side-props">
          <dl>
            <dt>Priority</dt><dd><span className={`prio prio-${c.priority}`}>{c.priority}</span></dd>
            <dt>Type</dt><dd className="cap">{c.type}</dd>
            <dt>Automated</dt><dd>{c.is_automated ? 'Yes' : 'No'}</dd>
            <dt>Estimate</dt><dd>{c.estimate || '—'}</dd>
            <dt>References</dt><dd>{c.refs ? <DefectLinks defects={c.refs.split(/[,\s]+/).filter(Boolean)} /> : '—'}</dd>
            <dt>Tags</dt><dd>{c.tags.length ? c.tags.map((t) => <span key={t} className="tag">{t}</span>) : '—'}</dd>
            <dt>Created</dt><dd>{fmtDateTime(c.created_at)}</dd>
          </dl>
        </aside>
      </div>

      {editing && sections.data && (
        <CaseEditor projectId={Number(pid)} sections={sections.data} initial={c} onClose={() => setEditing(false)} onSaved={(n) => kase.setData(n)} />
      )}
    </>
  )
}

function CaseResults({ caseId, projectId }: { caseId: number; projectId: string }) {
  const { data, error } = useAsync(() => api.get<Result[]>(`/cases/${caseId}/results`), [caseId])
  if (error) return <ErrorBox error={error} />
  if (!data) return <Loading />
  if (!data.length) return <p className="muted">This case has not been tested yet.</p>
  return (
    <table className="table">
      <thead><tr><th>Status</th><th>Run</th><th>Comment</th><th>Defects</th><th>By</th><th>When</th></tr></thead>
      <tbody>
        {data.map((r) => (
          <tr key={r.id}>
            <td><StatusBadge status={r.status} /></td>
            <td><Link to={`/projects/${projectId}/runs/${r.run_id}`}>{r.run_name}</Link></td>
            <td className="pre clamp">{r.comment}</td>
            <td><DefectLinks defects={r.defects} /></td>
            <td>{r.created_by_name}</td>
            <td className="small muted">{fmtDateTime(r.created_at)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

const showValue = (v: unknown) => {
  if (v === null || v === undefined || v === '') return '∅'
  if (Array.isArray(v)) return v.length === 0 ? '∅' : v.map((x) => (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(', ')
  return String(v)
}

export function CaseHistory({ caseId }: { caseId: number }) {
  const { data, error } = useAsync(() => api.get<AuditEntry[]>(`/cases/${caseId}/history`), [caseId])
  if (error) return <ErrorBox error={error} />
  if (!data) return <Loading />
  return (
    <ul className="history">
      {data.map((a) => (
        <li key={a.id}>
          <div><b>{a.user_name ?? 'Someone'}</b> {a.action} this case <span className="muted small">· {fmtDateTime(a.created_at)}</span></div>
          {a.action === 'updated' && (
            <ul className="changes">
              {Object.entries(a.changes as Record<string, { from: unknown; to: unknown }>).map(([field, ch]) => (
                <li key={field}>
                  <span className="field">{field.replace(/_/g, ' ')}</span>: <del>{showValue(ch.from)}</del> → <ins>{showValue(ch.to)}</ins>
                </li>
              ))}
            </ul>
          )}
        </li>
      ))}
    </ul>
  )
}
