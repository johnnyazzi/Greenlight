import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, can, CASE_TYPES, downloadFile, PRIORITIES, type Case, type Section } from '../api'
import { useAuth } from '../auth'
import CaseEditor from '../components/CaseEditor'
import ImportCases from '../components/ImportCases'
import { useFields } from '../components/fields'
import { Empty, ErrorBox, Loading, Modal, PageHeader, useAsync, useSubmit } from '../components/ui'

const PAGE = 200

export default function CasesPage() {
  const { pid } = useParams()
  const projectId = Number(pid)
  const { user } = useAuth()
  const navigate = useNavigate()
  const canWrite = can(user, 'tester')
  const isLead = can(user, 'lead')

  const [selectedSection, setSelectedSection] = useState<number | 'all'>('all')
  const [q, setQ] = useState('')
  const [priority, setPriority] = useState('')
  const [type, setType] = useState('')
  const [tag, setTag] = useState('')
  const [cf, setCf] = useState<Record<string, string>>({})
  const fields = useFields(pid)
  const filterFields = (fields.data ?? []).filter((f) => f.type === 'dropdown' || f.type === 'multi_select' || f.type === 'checkbox')
  const [checked, setChecked] = useState<Set<number>>(new Set())
  const [editing, setEditing] = useState<Case | 'new' | null>(null)
  const [importing, setImporting] = useState(false)
  const [sectionForm, setSectionForm] = useState<{ section: Section | null; parent: number | null } | null>(null)
  const [cases, setCases] = useState<Case[] | null>(null)
  const [total, setTotal] = useState(0)
  const [loadingMore, setLoadingMore] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const sections = useAsync(() => api.get<Section[]>(`/projects/${pid}/sections`), [pid])
  const query = new URLSearchParams()
  if (q) query.set('q', q)
  if (priority) query.set('priority', priority)
  if (type) query.set('type', type)
  if (tag) query.set('tag', tag)
  for (const [k, v] of Object.entries(cf)) if (v) query.set(`cf_${k}`, v)
  if (selectedSection !== 'all') {
    query.set('section_id', String(selectedSection))
    query.set('include_subsections', 'true')
  }
  const qs = query.toString()

  const load = useCallback(async (offset: number) => {
    const res = await api.page<Case>(`/projects/${pid}/cases?${qs}&summary=true&limit=${PAGE}&offset=${offset}`)
    setTotal(res.total)
    setCases((prev) => (offset === 0 ? res.items : [...(prev ?? []), ...res.items]))
  }, [pid, qs])

  const reload = useCallback(() => {
    setError(null)
    return load(0).catch((e) => setError(e.message))
  }, [load])

  useEffect(() => {
    // Debounce typing in the search box.
    const t = setTimeout(reload, q ? 250 : 0)
    return () => clearTimeout(t)
  }, [reload, q])

  const loadMore = async () => {
    setLoadingMore(true)
    try { await load(cases?.length ?? 0) } catch (e) { setError((e as Error).message) } finally { setLoadingMore(false) }
  }

  const visible = cases ?? []
  const sectionName = new Map(sections.data?.map((s) => [s.id, s.name]))

  // Group loaded cases by section, in tree order.
  const groups = useMemo(() => {
    const order = sections.data ? treeOrder(sections.data) : []
    const g = new Map<number | null, Case[]>()
    for (const c of visible) g.set(c.section_id, [...(g.get(c.section_id) ?? []), c])
    const keys = [...order.filter((id) => g.has(id)), ...(g.has(null) ? [null] : [])]
    return keys.map((k) => ({ section: k, cases: g.get(k)! }))
  }, [visible, sections.data])

  const toggle = (id: number) => {
    const next = new Set(checked)
    next.has(id) ? next.delete(id) : next.add(id)
    setChecked(next)
  }
  const allChecked = visible.length > 0 && visible.every((c) => checked.has(c.id))

  const deleteChecked = async () => {
    if (!confirm(`Delete ${checked.size} test case(s)? Results in past runs are kept.`)) return
    for (const id of checked) await api.del(`/cases/${id}`)
    setChecked(new Set())
    reload()
  }

  return (
    <>
      <PageHeader
        title="Test cases"
        sub={cases && `${total} case${total === 1 ? '' : 's'}${selectedSection !== 'all' || qs ? ' match' : ''}`}
        actions={
          <>
            {checked.size > 0 && canWrite && (
              <button className="btn secondary" onClick={() => navigate(`/projects/${pid}/runs?new=1&cases=${[...checked].join(',')}`)}>
                Create run from {checked.size} selected
              </button>
            )}
            {checked.size > 0 && canWrite && <button className="btn danger" onClick={deleteChecked}>Delete selected</button>}
            <button className="btn secondary" onClick={() => downloadFile(`/projects/${pid}/cases/export.csv?${qs}`, 'test-cases.csv')}>Export CSV</button>
            {canWrite && <button className="btn secondary" onClick={() => setImporting(true)}>Import</button>}
            {canWrite && <button className="btn" onClick={() => setEditing('new')}>Add case</button>}
          </>
        }
      />
      <ErrorBox error={sections.error || error} />
      <div className="split">
        <aside className="card tree">
          <div className="tree-head">
            <b>Sections</b>
            {canWrite && <button className="link small" onClick={() => setSectionForm({ section: null, parent: null })}>+ Add</button>}
          </div>
          <button className={`tree-item ${selectedSection === 'all' ? 'active' : ''}`} onClick={() => setSelectedSection('all')}>All cases</button>
          {sections.data && (
            <SectionTree
              sections={sections.data}
              parent={null}
              selected={selectedSection}
              onSelect={setSelectedSection}
              onEdit={canWrite ? (s) => setSectionForm({ section: s, parent: s.parent_id }) : undefined}
              onAddChild={canWrite ? (s) => setSectionForm({ section: null, parent: s.id }) : undefined}
            />
          )}
        </aside>

        <section className="grow">
          <div className="filters">
            <input type="search" placeholder="Search title or reference…" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Search" />
            <select value={priority} onChange={(e) => setPriority(e.target.value)} aria-label="Priority">
              <option value="">Any priority</option>
              {PRIORITIES.map((p) => <option key={p}>{p}</option>)}
            </select>
            <select value={type} onChange={(e) => setType(e.target.value)} aria-label="Type">
              <option value="">Any type</option>
              {CASE_TYPES.map((t) => <option key={t}>{t}</option>)}
            </select>
            <input placeholder="Tag" value={tag} onChange={(e) => setTag(e.target.value)} aria-label="Tag" className="short" />
            {filterFields.map((f) => (
              <select key={f.id} value={cf[f.key] ?? ''} onChange={(e) => setCf({ ...cf, [f.key]: e.target.value })} aria-label={f.name}>
                <option value="">{`Any ${f.name.toLowerCase()}`}</option>
                {f.type === 'checkbox'
                  ? <><option value="true">{f.name}: yes</option><option value="false">{f.name}: no</option></>
                  : <>{f.options.map((o) => <option key={o} value={o}>{`${f.name}: ${o}`}</option>)}<option value="none">{`${f.name}: not set`}</option></>}
              </select>
            ))}
          </div>
          {!cases ? <Loading /> : visible.length === 0 ? (
            <Empty>No test cases here.{canWrite && ' Use “Add case” to write one, or “Import” to bring in a spreadsheet.'}</Empty>
          ) : (
            <>
              <table className="table">
                <thead>
                  <tr>
                    <th className="chk"><input type="checkbox" aria-label="Select all loaded" checked={allChecked} onChange={() => setChecked(allChecked ? new Set() : new Set(visible.map((c) => c.id)))} /></th>
                    <th>ID</th><th>Title</th><th>Priority</th><th>Type</th><th>Tags</th><th>Updated</th>
                  </tr>
                </thead>
                {groups.map((g) => (
                  <tbody key={g.section ?? 'none'}>
                    <tr className="group-row"><td colSpan={7}>{g.section ? sectionName.get(g.section) : 'No section'}</td></tr>
                    {g.cases.map((c) => (
                      <tr key={c.id}>
                        <td className="chk"><input type="checkbox" aria-label={`Select C${c.id}`} checked={checked.has(c.id)} onChange={() => toggle(c.id)} /></td>
                        <td className="mono">C{c.id}</td>
                        <td>
                          <Link to={`/projects/${pid}/cases/${c.id}`}>{c.title}</Link>
                          {c.is_automated && <span className="badge small" title="Automated">auto</span>}
                        </td>
                        <td><span className={`prio prio-${c.priority}`}>{c.priority}</span></td>
                        <td className="cap">{c.type}</td>
                        <td>{c.tags.map((t) => <button key={t} className="tag" onClick={() => setTag(t)}>{t}</button>)}</td>
                        <td className="muted small">{new Date(c.updated_at).toLocaleDateString()}</td>
                      </tr>
                    ))}
                  </tbody>
                ))}
              </table>
              {visible.length < total && (
                <div className="load-more">
                  <span className="muted small">Showing {visible.length} of {total}</span>
                  <button className="btn secondary" onClick={loadMore} disabled={loadingMore}>{loadingMore ? 'Loading…' : `Load ${Math.min(PAGE, total - visible.length)} more`}</button>
                </div>
              )}
            </>
          )}
        </section>
      </div>

      {editing && sections.data && (
        <CaseEditor
          projectId={projectId}
          sections={sections.data}
          initial={editing === 'new' ? null : editing}
          defaultSection={selectedSection === 'all' ? null : selectedSection}
          onClose={() => setEditing(null)}
          onSaved={() => reload()}
        />
      )}
      {importing && sections.data && (
        <ImportCases projectId={projectId} sections={sections.data} onClose={() => setImporting(false)} onImported={() => { sections.reload(); reload() }} />
      )}
      {sectionForm && (
        <SectionForm
          projectId={projectId}
          section={sectionForm.section}
          parent={sectionForm.parent}
          canDelete={isLead}
          onClose={() => setSectionForm(null)}
          onSaved={() => { sections.reload(); reload() }}
        />
      )}
    </>
  )
}

function treeOrder(sections: Section[]): number[] {
  const out: number[] = []
  const walk = (parent: number | null) => {
    for (const s of sections.filter((x) => x.parent_id === parent)) {
      out.push(s.id)
      walk(s.id)
    }
  }
  walk(null)
  return out
}

function SectionTree({ sections, parent, selected, onSelect, onEdit, onAddChild }: {
  sections: Section[]; parent: number | null; selected: number | 'all'; onSelect: (id: number) => void
  onEdit?: (s: Section) => void; onAddChild?: (s: Section) => void
}) {
  const children = sections.filter((s) => s.parent_id === parent)
  if (!children.length) return null
  return (
    <ul className="tree-list">
      {children.map((s) => (
        <li key={s.id}>
          <div className={`tree-item ${selected === s.id ? 'active' : ''}`}>
            <button className="tree-label" onClick={() => onSelect(s.id)}>{s.name}</button>
            {onAddChild && <button className="icon-btn small" title="Add subsection" aria-label={`Add subsection to ${s.name}`} onClick={() => onAddChild(s)}>+</button>}
            {onEdit && <button className="icon-btn small" title="Edit section" aria-label={`Edit ${s.name}`} onClick={() => onEdit(s)}>✎</button>}
          </div>
          <SectionTree sections={sections} parent={s.id} selected={selected} onSelect={onSelect} onEdit={onEdit} onAddChild={onAddChild} />
        </li>
      ))}
    </ul>
  )
}

function SectionForm({ projectId, section, parent, canDelete, onClose, onSaved }: {
  projectId: number; section: Section | null; parent: number | null; canDelete: boolean; onClose: () => void; onSaved: () => void
}) {
  const [name, setName] = useState(section?.name ?? '')
  const [description, setDescription] = useState(section?.description ?? '')
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      if (section) await api.patch(`/sections/${section.id}`, { name, description })
      else await api.post(`/projects/${projectId}/sections`, { name, description, parent_id: parent })
      onSaved()
      onClose()
    })
  const remove = () =>
    confirm(`Delete section "${section!.name}", its subsections and their test cases?`) &&
    submit(async () => {
      await api.del(`/sections/${section!.id}`)
      onSaved()
      onClose()
    })
  return (
    <Modal title={section ? 'Edit section' : parent ? 'New subsection' : 'New section'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={2} /></label>
        <div className="form-actions">
          {section && canDelete && <button type="button" className="btn danger" onClick={remove}>Delete</button>}
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy}>Save</button>
        </div>
      </form>
    </Modal>
  )
}
