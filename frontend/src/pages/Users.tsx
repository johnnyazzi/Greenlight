import { useState } from 'react'
import { api, fmtDate, type Role, type User } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, Loading, Modal, PageHeader, useAsync, useSubmit } from '../components/ui'

const ROLES: { role: Role; help: string }[] = [
  { role: 'viewer', help: 'Read-only access' },
  { role: 'tester', help: 'Write test cases, create runs, record results' },
  { role: 'lead', help: 'Also manage projects, milestones, plans and deletions' },
  { role: 'admin', help: 'Also manage users' },
]

export default function UsersPage() {
  const { user: me } = useAuth()
  const { data, error, reload } = useAsync(() => api.get<User[]>('/users'), [])
  const [editing, setEditing] = useState<User | 'new' | null>(null)
  return (
    <main className="content narrow">
      <PageHeader title="Users" actions={<button className="btn" onClick={() => setEditing('new')}>Add user</button>} />
      <ErrorBox error={error} />
      <div className="card small">
        {ROLES.map((r) => <div key={r.role}><b className="cap">{r.role}</b> — {r.help}</div>)}
      </div>
      {!data ? <Loading /> : (
        <table className="table">
          <thead><tr><th>Name</th><th>Email</th><th>Role</th><th>Status</th><th>Added</th><th /></tr></thead>
          <tbody>
            {data.map((u) => (
              <tr key={u.id} className={u.is_active ? '' : 'faded'}>
                <td>{u.name}{u.id === me!.id && <span className="muted"> (you)</span>}</td>
                <td>{u.email}</td>
                <td className="cap">{u.role}</td>
                <td>{u.is_active ? 'Active' : 'Deactivated'}</td>
                <td className="small muted">{fmtDate(u.created_at)}</td>
                <td><button className="link" onClick={() => setEditing(u)}>Edit</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {editing && <UserForm user={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={reload} />}
    </main>
  )
}

function UserForm({ user, onClose, onSaved }: { user: User | null; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(user?.name ?? '')
  const [email, setEmail] = useState(user?.email ?? '')
  const [role, setRole] = useState<Role>(user?.role ?? 'tester')
  const [active, setActive] = useState(user?.is_active ?? true)
  const [password, setPassword] = useState('')
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      if (user) await api.patch(`/users/${user.id}`, { name, role, is_active: active, ...(password ? { password } : {}) })
      else await api.post('/users', { name, email, role, password })
      onSaved()
      onClose()
    })
  return (
    <Modal title={user ? `Edit ${user.name}` : 'Add user'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus /></label>
        <label>Email<input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required disabled={!!user} /></label>
        <label>Role
          <select value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {ROLES.map((r) => <option key={r.role} value={r.role}>{r.role}</option>)}
          </select>
        </label>
        <label>{user ? 'Reset password (leave blank to keep)' : 'Initial password'}
          <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} required={!user} autoComplete="new-password" />
        </label>
        {user && <label className="check"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} /> Active</label>}
        <div className="form-actions"><span className="spacer" /><button type="button" className="btn secondary" onClick={onClose}>Cancel</button><button className="btn" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}
