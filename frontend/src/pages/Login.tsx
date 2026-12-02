import { useEffect, useState, type FormEvent } from 'react'
import { useSearchParams } from 'react-router-dom'
import { api, type AuthProviders } from '../api'
import { useAuth } from '../auth'
import { ErrorBox, useSubmit } from '../components/ui'

export default function LoginPage() {
  const { login } = useAuth()
  const [params] = useSearchParams()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [providers, setProviders] = useState<AuthProviders | null>(null)
  const [showPassword, setShowPassword] = useState(false)
  const { busy, error, submit } = useSubmit()
  const ssoError = params.get('sso_error')

  useEffect(() => {
    api.get<AuthProviders>('/auth/providers')
      .then(setProviders)
      .catch(() => setProviders({ password_login: 'all', sso: null }))
  }, [])

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    submit(() => login(email, password))
  }

  // Return to the page the user originally asked for after signing in.
  const here = window.location.pathname
  const next = here.startsWith('/login') ? '/' : here + window.location.search
  const sso = providers?.sso
  const passwordMode = providers?.password_login ?? 'all'
  const passwordVisible = passwordMode === 'all' || (passwordMode === 'admins' && (showPassword || !sso))

  return (
    <div className="login-page">
      <div className="card login-card">
        <div className="brand big"><span className="brand-dot" aria-hidden="true" />Greenlight</div>
        <p className="muted">Test case management for your QA team</p>
        <ErrorBox error={ssoError || error} />
        {!providers ? null : (
          <>
            {sso && (
              <a className="btn sso-btn" href={`${sso.login_url}?next=${encodeURIComponent(next)}`}>
                <span className="sso-icon" aria-hidden="true">
                  <i /><i /><i /><i />
                </span>
                {sso.label}
              </a>
            )}
            {sso && passwordMode === 'admins' && !showPassword && (
              <button className="link small center" onClick={() => setShowPassword(true)}>Administrator sign-in with a password</button>
            )}
            {sso && passwordVisible && <div className="divider"><span>{passwordMode === 'admins' ? 'Administrators' : 'or'}</span></div>}
            {passwordVisible && (
              <form onSubmit={onSubmit}>
                <label>Email<input type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus={!sso} required autoComplete="username" /></label>
                <label>Password<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" /></label>
                <button className={`btn ${sso ? 'secondary' : ''}`} disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
              </form>
            )}
          </>
        )}
      </div>
    </div>
  )
}
