import { useState } from 'react'
import { api, fmtDateTime, type ApiToken } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, Loading, PageHeader, useAsync, useSubmit } from '../components/ui'

export default function SettingsPage() {
  const { user, config } = useAuth()
  return (
    <main className="content narrow">
      <PageHeader title="Settings" sub={`${user!.name} · ${user!.email} · ${user!.role}`} />
      {user!.has_password && config?.password_login !== 'off' ? <PasswordCard /> : (
        <section className="card"><h2>Sign-in</h2><p className="muted">You sign in with your organisation account (single sign-on), so there is no Greenlight password to change.</p></section>
      )}
      <TokensCard />
      <p className="muted small">Greenlight {config?.version} · database: {config?.db_driver === 'sqlserver' ? 'SQL Server' : 'PostgreSQL'}</p>
    </main>
  )
}

function PasswordCard() {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [done, setDone] = useState(false)
  const { busy, error, submit } = useSubmit()
  const save = () =>
    submit(async () => {
      await api.post('/auth/password', { current_password: current, new_password: next })
      setCurrent(''); setNext(''); setDone(true)
    })
  return (
    <section className="card">
      <h2>Change password</h2>
      <form onSubmit={(e) => { e.preventDefault(); setDone(false); save() }} className="form-row">
        <label>Current password<input type="password" value={current} onChange={(e) => setCurrent(e.target.value)} required autoComplete="current-password" /></label>
        <label>New password<input type="password" value={next} onChange={(e) => setNext(e.target.value)} required minLength={8} autoComplete="new-password" /></label>
        <button className="btn align-end" disabled={busy}>Update</button>
      </form>
      <ErrorBox error={error} />
      {done && <div className="success">Password updated.</div>}
    </section>
  )
}

function TokensCard() {
  const tokens = useAsync(() => api.get<ApiToken[]>('/tokens'), [])
  const [name, setName] = useState('')
  const [created, setCreated] = useState<ApiToken | null>(null)
  const { busy, error, submit } = useSubmit()
  const create = () =>
    submit(async () => {
      setCreated(await api.post<ApiToken>('/tokens', { name }))
      setName('')
      tokens.reload()
    })
  const origin = window.location.origin
  return (
    <section className="card">
      <h2>API tokens</h2>
      <p className="muted small">Tokens let CI pipelines and test frameworks report results as you. Treat them like passwords.</p>
      <form onSubmit={(e) => { e.preventDefault(); create() }} className="form-row">
        <label>Token name<input value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. GitHub Actions" required /></label>
        <button className="btn align-end" disabled={busy}>Create token</button>
      </form>
      <ErrorBox error={error} />
      {created && (
        <div className="notice">
          Copy this token now — it will not be shown again:
          <code className="token">{created.token}</code>
          <button className="btn small secondary" onClick={() => navigator.clipboard.writeText(created.token!)}>Copy</button>
        </div>
      )}
      {!tokens.data ? <Loading /> : tokens.data.length > 0 && (
        <table className="table compact">
          <thead><tr><th>Name</th><th>Token</th><th>Created</th><th>Last used</th><th /></tr></thead>
          <tbody>
            {tokens.data.map((t) => (
              <tr key={t.id}>
                <td>{t.name}</td>
                <td className="mono">{t.prefix}…</td>
                <td className="small">{fmtDateTime(t.created_at)}</td>
                <td className="small">{t.last_used_at ? fmtDateTime(t.last_used_at) : 'Never'}</td>
                <td><button className="link" onClick={() => confirm(`Revoke "${t.name}"?`) && api.del(`/tokens/${t.id}`).then(tokens.reload)}>Revoke</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <h3>Reporting results from CI</h3>
      <pre className="code">{`curl -X POST ${origin}/api/v1/runs/<RUN_ID>/results \\
  -H "Authorization: Bearer $GREENLIGHT_TOKEN" \\
  -H "Content-Type: application/json" \\
  -d '{
    "add_missing": true,
    "results": [
      {"case_id": 101, "status": "passed", "elapsed": "2s"},
      {"case_id": 102, "status": "failed", "comment": "Timeout", "defects": ["WEB-42"]}
    ]
  }'`}</pre>
      <p className="muted small">
        Create a run first with <code>POST /api/v1/projects/&lt;PROJECT_ID&gt;/runs</code> and a body like <code>{'{"name": "Nightly #512", "include_all": true}'}</code>. See <code>docs/API.md</code> for every endpoint.
      </p>
    </section>
  )
}
