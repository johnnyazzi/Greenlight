import { Link } from 'react-router-dom'
import { api, type CustomField, type FieldValue, type Step } from '../api'
import { useAsync } from './ui'

export function useFields(projectId: number | string | undefined) {
  return useAsync(() => (projectId ? api.get<CustomField[]>(`/projects/${projectId}/fields`) : Promise.resolve([])), [projectId])
}

/** Human-readable value of a custom field. */
export function FieldDisplay({ field, value }: { field: CustomField; value: FieldValue | undefined }) {
  if (field.type === 'checkbox') return <span>{value ? 'Yes' : 'No'}</span>
  if (value === undefined || value === null || (Array.isArray(value) && value.length === 0)) return <span className="muted">—</span>
  switch (field.type) {
    case 'multi_select':
      return <>{(value as string[]).map((v) => <span key={v} className="tag">{v}</span>)}</>
    case 'url':
      return <a href={String(value)} target="_blank" rel="noopener noreferrer">{String(value).replace(/^https?:\/\//, '').slice(0, 40)}</a>
    case 'date':
      return <span>{new Date(String(value) + 'T00:00:00').toLocaleDateString()}</span>
    case 'long_text':
      return <span className="pre">{String(value)}</span>
  }
  return <span>{String(value)}</span>
}

/** Read-only list of custom fields as <dt>/<dd> pairs. */
export function FieldList({ fields, values }: { fields: CustomField[]; values: Record<string, FieldValue> | undefined }) {
  return (
    <>
      {fields.map((f) => (
        <div key={f.id} className="dl-pair">
          <dt>{f.name}</dt>
          <dd><FieldDisplay field={f} value={values?.[f.key]} /></dd>
        </div>
      ))}
    </>
  )
}

/** Input for one custom field. `null` means "no value". */
export function FieldInput({ field, value, onChange }: { field: CustomField; value: FieldValue | undefined; onChange: (v: FieldValue | null) => void }) {
  const label = <>{field.name}{field.is_required && <span className="required" aria-label="required"> *</span>}</>
  const help = field.description && <span className="muted small field-help">{field.description}</span>
  switch (field.type) {
    case 'checkbox':
      return (
        <label className="check"><input type="checkbox" checked={!!value} onChange={(e) => onChange(e.target.checked)} /> {label}</label>
      )
    case 'dropdown':
      return (
        <label>{label}
          <select value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || null)} required={field.is_required}>
            <option value="">(None)</option>
            {field.options.map((o) => <option key={o}>{o}</option>)}
            {typeof value === 'string' && value && !field.options.includes(value) && <option>{value}</option>}
          </select>
          {help}
        </label>
      )
    case 'multi_select': {
      const set = new Set((value as string[]) ?? [])
      const toggle = (o: string) => {
        const next = new Set(set)
        next.has(o) ? next.delete(o) : next.add(o)
        onChange(field.options.filter((x) => next.has(x)))
      }
      return (
        <fieldset className="multi">
          <legend>{label}</legend>
          {field.options.map((o) => (
            <label key={o} className="check inline-check"><input type="checkbox" checked={set.has(o)} onChange={() => toggle(o)} /> {o}</label>
          ))}
          {help}
        </fieldset>
      )
    }
    case 'long_text':
      return <label>{label}<textarea rows={3} value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || null)} required={field.is_required} />{help}</label>
    case 'number':
      return (
        <label>{label}
          <input type="number" step="any" value={value === undefined || value === null ? '' : String(value)}
            onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))} required={field.is_required} />
          {help}
        </label>
      )
    case 'date':
      return <label>{label}<input type="date" value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || null)} required={field.is_required} />{help}</label>
    case 'url':
      return <label>{label}<input type="url" placeholder="https://" value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || null)} required={field.is_required} />{help}</label>
  }
  return <label>{label}<input value={(value as string) ?? ''} onChange={(e) => onChange(e.target.value || null)} required={field.is_required} maxLength={1000} />{help}</label>
}

/**
 * Steps table. Accepts either a case's own steps (placeholders carrying shared_steps)
 * or a flattened list (steps carrying shared_title); shared steps are grouped under
 * their set's title.
 */
export function StepsTable({ steps, projectId }: { steps: Step[]; projectId?: number | string }) {
  type Row = { step: Step; n: number }
  type Group = { sharedId?: number; title?: string; rows: Row[] }
  const groups: Group[] = []
  let n = 0
  for (const st of steps) {
    if (st.shared_steps) {
      groups.push({ sharedId: st.shared_step_id, title: st.shared_title, rows: st.shared_steps.map((s) => ({ step: s, n: ++n })) })
      continue
    }
    const last = groups[groups.length - 1]
    if (st.shared_step_id && last?.sharedId === st.shared_step_id) {
      last.rows.push({ step: st, n: ++n })
    } else {
      groups.push({ sharedId: st.shared_step_id, title: st.shared_title, rows: [{ step: st, n: ++n }] })
    }
  }
  return (
    <table className="table steps-table">
      <thead><tr><th>#</th><th>Action</th><th>Expected result</th></tr></thead>
      {groups.map((g, i) => (
        <tbody key={i} className={g.sharedId ? 'shared-group' : ''}>
          {g.sharedId && (
            <tr className="shared-head">
              <td colSpan={3}>
                <span className="badge small">Shared</span>{' '}
                {projectId ? <Link to={`/projects/${projectId}/shared-steps?open=${g.sharedId}`}>{g.title}</Link> : g.title}
              </td>
            </tr>
          )}
          {g.rows.map((r) => (
            <tr key={r.n}><td>{r.n}</td><td className="pre">{r.step.content}</td><td className="pre">{r.step.expected}</td></tr>
          ))}
        </tbody>
      ))}
    </table>
  )
}
