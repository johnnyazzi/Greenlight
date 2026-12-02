import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, getToken, setToken, setUnauthorizedHandler, type AppConfig, type User } from './api'

interface AuthState {
  user: User | null
  config: AppConfig | null
  loading: boolean
  login: (email: string, password: string) => Promise<void>
  logout: () => void
}

const AuthContext = createContext<AuthState>(null!)
export const useAuth = () => useContext(AuthContext)

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [config, setConfig] = useState<AppConfig | null>(null)
  const [loading, setLoading] = useState(true)

  const logout = useCallback(() => {
    setToken(null)
    setUser(null)
  }, [])

  const loadSession = useCallback(async () => {
    const [u, c] = await Promise.all([api.get<User>('/auth/me'), api.get<AppConfig>('/config')])
    setUser(u)
    setConfig(c)
  }, [])

  // useNavigate changes identity on every navigation; keep it out of the effect's deps
  // so this start-up logic runs once.
  const navigate = useNavigate()
  const navRef = useRef(navigate)
  navRef.current = navigate

  useEffect(() => {
    setUnauthorizedHandler(logout)
    // Back from single sign-on: the session token arrives in the URL fragment.
    let next: string | null = null
    if (window.location.pathname === '/login/callback') {
      const p = new URLSearchParams(window.location.hash.slice(1))
      const token = p.get('token')
      if (token) setToken(token)
      const n = p.get('next') ?? '/'
      next = n.startsWith('/') && !n.startsWith('//') ? n : '/'
      window.history.replaceState(null, '', '/') // drop the token from the address bar
    }
    if (!getToken()) {
      if (next) navRef.current('/', { replace: true })
      setLoading(false)
      return
    }
    loadSession()
      .then(() => { if (next) navRef.current(next, { replace: true }) })
      .catch(logout)
      .finally(() => setLoading(false))
  }, [logout, loadSession])

  const login = async (email: string, password: string) => {
    const res = await api.post<{ token: string }>('/auth/login', { email, password })
    setToken(res.token)
    await loadSession()
  }

  return <AuthContext.Provider value={{ user, config, loading, login, logout }}>{children}</AuthContext.Provider>
}
