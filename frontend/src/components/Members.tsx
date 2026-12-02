import { useEffect, useState } from 'react'
import { api, type User } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, Loading, Modal, useAsync, useSubmit } from './ui'

/** Cached member list for assignment dropdowns. */
export function useMembers(projectId: number | string | undefined) {
  return useAsync(() => (projectId ? api.get<User[]>(`/projects/${projectId}/members`) : Promise.resolve([])), [projectId])
}

export default function MembersDialog({ projectId, projectName, onClose }: { projectId: number; projectName: string; onClose: () => void }) {
  const { user: me } = useAuth()
  const users = useAsync(() => api.get<User[]>('/users'), [])
  const members = useAsync(() => api.get<User[]>(`/projects/${projectId}/members`), [projectId])
  const [selected, setSelected] = useState<Set<number> | null>(null)
  const [filter, setFilter] = useState('')
  const { busy, error, submit } = useSubmit()

  useEffect(() => {
    if (members.data && !selected) setSelected(new Set(members.data.map((u) => u.id)))
  }, [members.data, selected])

  const toggle = (id: number) => {
    const next = new Set(selected)
    next.has(id) ? next.delete(id) : next.add(id)
    setSelected(next)
  }
  const save = () =>
    submit(async () => {
      await api.put(`/projects/${projectId}/members`, { user_ids: [...selected!] })
      onClose()
    })

  const f = filter.toLowerCase()
  const list = users.data?.filter((u) => u.is_active && (!f || u.name.toLowerCase().includes(f) || u.email.toLowerCase().includes(f)))

  return (
    <Modal title={`Members of ${projectName}`} onClose={onClose}>
      <p className="muted small">Only members can see this project and be assigned its tests. Admins can always see every project.</p>
      <ErrorBox error={error || users.error || members.error} />
      {!list || !selected ? <Loading /> : (
        <>
          <input type="search" placeholder="Filter people…" value={filter} onChange={(e) => setFilter(e.target.value)} aria-label="Filter people" />
          <div className="picker-list" style={{ marginTop: 8 }}>
            {list.map((u) => (
              <label key={u.id} className="check picker-item-plain">
                <input type="checkbox" checked={selected.has(u.id)} onChange={() => toggle(u.id)}
                  disabled={u.id === me!.id && me!.role !== 'admin'} />
                <span>{u.name}</span> <span className="muted small">{u.email} · {u.role}</span>
              </label>
            ))}
          </div>
          <div className="form-actions">
            <span className="muted small">{selected.size} members</span>
            <span className="spacer" />
            <button className="btn secondary" onClick={onClose}>Cancel</button>
            <button className="btn" onClick={save} disabled={busy}>Save</button>
          </div>
        </>
      )}
    </Modal>
  )
}
