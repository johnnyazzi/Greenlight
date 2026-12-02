import { useState, type FormEvent } from 'react'
import { useAuth } from '../auth'
import { ErrorBox, useSubmit } from '../components/ui'

export default function LoginPage() {
  const { login } = useAuth()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { busy, error, submit } = useSubmit()

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    submit(() => login(email, password))
  }

  return (
    <div className="login-page">
      <form className="card login-card" onSubmit={onSubmit}>
        <div className="brand big"><span className="brand-dot" aria-hidden="true" />Greenlight</div>
        <p className="muted">Test case management for your QA team</p>
        <ErrorBox error={error} />
        <label>Email<input type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoFocus required autoComplete="username" /></label>
        <label>Password<input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" /></label>
        <button className="btn" disabled={busy}>{busy ? 'Signing in…' : 'Sign in'}</button>
      </form>
    </div>
  )
}
