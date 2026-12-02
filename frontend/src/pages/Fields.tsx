import { useState } from 'react'
import { useParams } from 'react-router-dom'
import { api, can, FIELD_TYPES, type CustomField, type FieldType } from '../api'
import { useAuth } from '../auth'
import { useFields } from '../components/fields'
import { Empty, ErrorBox, Loading, Modal, PageHeader, useSubmit } from '../components/ui'

const typeLabel = (t: FieldType) => FIELD_TYPES.find((x) => x.type === t)?.label ?? t

export default function FieldsPage() {
  const { pid } = useParams()
  const { user } = useAuth()
  const isLead = can(user, 'lead')
  const fields = useFields(pid)
  const [editing, setEditing] = useState<CustomField | 'new' | null>(null)
  const { error, submit } = useSubmit()

  const move = (i: number, d: number) =>
    submit(async () => {
      const list = [...fields.data!]
      const j = i + d
      ;[list[i], list[j]] = [list[j], list[i]]
      await Promise.all(list.map((f, k) => (f.sort_order !== k ? api.patch(`/fields/${f.id}`, { sort_order: k }) : null)))
      await fields.reload()
    })

  return (
    <>
      <PageHeader
        title="Custom fields"
        sub="Extra fields on this project's test cases. They show in the case editor, run execution, filters, import and export."
        actions={isLead && <button className="btn" onClick={() => setEditing('new')}>Add field</button>}
      />
      <ErrorBox error={fields.error || error} />
      {!fields.data ? <Loading /> : fields.data.length === 0 ? (
        <Empty>No custom fields.{isLead && ' Add fields such as Component, Browser or Story points.'}</Empty>
      ) : (
        <table className="table">
          <thead><tr><th>Name</th><th>Type</th><th>API key</th><th>Options</th><th>Required</th>{isLead && <th />}</tr></thead>
          <tbody>
            {fields.data.map((f, i) => (
              <tr key={f.id}>
                <td>{f.name}{f.description && <div className="muted small">{f.description}</div>}</td>
                <td>{typeLabel(f.type)}</td>
                <td className="mono muted">{f.key}</td>
                <td className="small">{f.options.join(', ') || <span className="muted">—</span>}</td>
                <td>{f.is_required ? 'Yes' : 'No'}</td>
                {isLead && (
                  <td className="nowrap">
                    <button className="icon-btn small" aria-label="Move up" disabled={i === 0} onClick={() => move(i, -1)}>↑</button>
                    <button className="icon-btn small" aria-label="Move down" disabled={i === fields.data!.length - 1} onClick={() => move(i, 1)}>↓</button>
                    <button className="link" onClick={() => setEditing(f)}>Edit</button>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {editing && <FieldForm projectId={pid!} field={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={fields.reload} />}
    </>
  )
}

function FieldForm({ projectId, field, onClose, onSaved }: { projectId: string; field: CustomField | null; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(field?.name ?? '')
  const [type, setType] = useState<FieldType>(field?.type ?? 'dropdown')
  const [description, setDescription] = useState(field?.description ?? '')
  const [options, setOptions] = useState(field?.options.join('\n') ?? '')
  const [required, setRequired] = useState(field?.is_required ?? false)
  const { busy, error, submit } = useSubmit()
  const hasOptions = type === 'dropdown' || type === 'multi_select'
  const opts = options.split('\n').map((o) => o.trim()).filter(Boolean)

  const save = () =>
    submit(async () => {
      const body = { name, description, is_required: required, ...(hasOptions ? { options: opts } : {}) }
      if (field) await api.patch(`/fields/${field.id}`, body)
      else await api.post(`/projects/${projectId}/fields`, { ...body, type })
      onSaved()
      onClose()
    })
  const remove = () =>
    confirm(`Delete the field "${field!.name}" and its value on every case? This cannot be undone.`) &&
    submit(async () => { await api.del(`/fields/${field!.id}`); onSaved(); onClose() })

  return (
    <Modal title={field ? `Edit ${field.name}` : 'Add custom field'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus maxLength={100} placeholder="e.g. Browser" /></label>
        <label>Type
          <select value={type} onChange={(e) => setType(e.target.value as FieldType)} disabled={!!field}>
            {FIELD_TYPES.map((t) => <option key={t.type} value={t.type}>{t.label}</option>)}
          </select>
          {field && <span className="muted small field-help">The type can't be changed once a field exists.</span>}
        </label>
        {hasOptions && (
          <label>Options (one per line)
            <textarea rows={5} value={options} onChange={(e) => setOptions(e.target.value)} placeholder={'Chrome\nFirefox\nSafari'} required />
            {field && <span className="muted small field-help">Removing an option keeps it on cases that already use it.</span>}
          </label>
        )}
        <label>Help text<input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Shown under the field in the case editor" /></label>
        <label className="check"><input type="checkbox" checked={required} onChange={(e) => setRequired(e.target.checked)} /> Required on new cases</label>
        <div className="form-actions">
          {field && <button type="button" className="btn danger" onClick={remove} disabled={busy}>Delete</button>}
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy}>Save</button>
        </div>
      </form>
    </Modal>
  )
}
