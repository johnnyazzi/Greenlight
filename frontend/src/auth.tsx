import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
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

  useEffect(() => {
    setUnauthorizedHandler(logout)
    if (!getToken()) {
      setLoading(false)
      return
    }
    loadSession().catch(logout).finally(() => setLoading(false))
  }, [logout, loadSession])

  const login = async (email: string, password: string) => {
    const res = await api.post<{ token: string }>('/auth/login', { email, password })
    setToken(res.token)
    await loadSession()
  }

  return <AuthContext.Provider value={{ user, config, loading, login, logout }}>{children}</AuthContext.Provider>
}
