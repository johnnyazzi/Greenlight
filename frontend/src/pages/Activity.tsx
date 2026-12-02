import { Link, useParams } from 'react-router-dom'
import { api, fmtDateTime, type AuditEntry } from '../api'
import { Empty, ErrorBox, Loading, PageHeader, useAsync } from '../components/ui'

export default function ActivityPage() {
  const { pid } = useParams()
  const { data, error } = useAsync(() => api.get<AuditEntry[]>(`/projects/${pid}/activity`), [pid])
  const linkFor = (a: AuditEntry) =>
    a.action === 'deleted' ? null
      : a.entity_type === 'case' ? `/projects/${pid}/cases/${a.entity_id}`
      : a.entity_type === 'run' ? `/projects/${pid}/runs/${a.entity_id}`
      : a.entity_type === 'plan' ? `/projects/${pid}/plans/${a.entity_id}`
      : null
  return (
    <>
      <PageHeader title="Activity" sub="The 100 most recent changes in this project" />
      <ErrorBox error={error} />
      {!data ? <Loading /> : data.length === 0 ? <Empty>No activity yet.</Empty> : (
        <table className="table">
          <thead><tr><th>When</th><th>Who</th><th>What</th></tr></thead>
          <tbody>
            {data.map((a) => {
              const href = linkFor(a)
              return (
                <tr key={a.id}>
                  <td className="small muted nowrap">{fmtDateTime(a.created_at)}</td>
                  <td>{a.user_name ?? '—'}</td>
                  <td>{href ? <Link to={href}>{a.summary}</Link> : a.summary}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
    </>
  )
}
