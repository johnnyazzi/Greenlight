import { useState } from 'react'
import { api, fmtDate, fmtDateTime, type Role, type User } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, Loading, Modal, PageHeader, useAsync, useSubmit } from '../components/ui'

const ROLES: { role: Role; help: string }[] = [
  { role: 'viewer', help: 'Read-only access' },
  { role: 'tester', help: 'Write test cases, create runs, record results' },
  { role: 'lead', help: 'Also manage projects, milestones, plans and deletions' },
  { role: 'admin', help: 'Also manage users' },
]

export default function UsersPage() {
  const { user: me, config } = useAuth()
  const { data, error, reload } = useAsync(() => api.get<User[]>('/users'), [])
  const ssoOnly = config?.password_login === 'off'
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
          <thead><tr><th>Name</th><th>Email</th><th>Role</th><th>Sign-in</th><th>Status</th><th>Last sign-in</th><th /></tr></thead>
          <tbody>
            {data.map((u) => (
              <tr key={u.id} className={u.is_active ? '' : 'faded'}>
                <td>{u.name}{u.id === me!.id && <span className="muted"> (you)</span>}</td>
                <td>{u.email}</td>
                <td className="cap">{u.role}</td>
                <td className="small">{[u.sso_linked && 'Single sign-on', u.has_password && !ssoOnly && 'Password'].filter(Boolean).join(' + ') || <span className="muted">Not signed in yet</span>}</td>
                <td>{u.is_active ? 'Active' : 'Deactivated'}</td>
                <td className="small muted" title={`Added ${fmtDate(u.created_at)}`}>{u.last_login_at ? fmtDateTime(u.last_login_at) : 'Never'}</td>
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
  const { config } = useAuth()
  const ssoOnly = config?.password_login === 'off'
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
        {ssoOnly ? (
          !user && <p className="muted small">They sign in with their organisation account. Their email must match the one in your directory.</p>
        ) : (
          <label>{user ? (user.has_password ? 'Reset password (leave blank to keep)' : 'Set a password (optional; leave blank for single sign-on only)')
            : config?.sso_enabled ? 'Password (optional; leave blank if they will use single sign-on)' : 'Initial password'}
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} minLength={8} required={!user && !config?.sso_enabled} autoComplete="new-password" />
          </label>
        )}
        {user?.sso_linked && <p className="muted small">This account signs in with single sign-on. Role changes made here are kept unless a group mapping assigns a different role.</p>}
        {user && <label className="check"><input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)} /> Active</label>}
        <div className="form-actions"><span className="spacer" /><button type="button" className="btn secondary" onClick={onClose}>Cancel</button><button className="btn" disabled={busy}>Save</button></div>
      </form>
    </Modal>
  )
}
