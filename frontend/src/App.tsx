import { NavLink, Navigate, Outlet, Route, Routes, useParams, Link } from 'react-router-dom'
import { api, can, type Project } from './api'
import { useAuth } from './auth'
import { useAsync } from './components/ui'
import LoginPage from './pages/Login'
import ProjectsPage from './pages/Projects'
import DashboardPage from './pages/Dashboard'
import CasesPage from './pages/Cases'
import CaseDetailPage from './pages/CaseDetail'
import RunsPage from './pages/Runs'
import RunDetailPage from './pages/RunDetail'
import MilestonesPage from './pages/Milestones'
import PlanDetailPage from './pages/PlanDetail'
import ActivityPage from './pages/Activity'
import SharedStepsPage from './pages/SharedSteps'
import FieldsPage from './pages/Fields'
import UsersPage from './pages/Users'
import SettingsPage from './pages/Settings'

export default function App() {
  const { user, loading } = useAuth()
  if (loading) return <div className="pad muted">Loading…</div>
  if (!user) {
    return (
      <Routes>
        <Route path="*" element={<LoginPage />} />
      </Routes>
    )
  }
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route index element={<ProjectsPage />} />
        <Route path="projects/:pid" element={<ProjectLayout />}>
          <Route index element={<DashboardPage />} />
          <Route path="cases" element={<CasesPage />} />
          <Route path="cases/:cid" element={<CaseDetailPage />} />
          <Route path="runs" element={<RunsPage />} />
          <Route path="runs/:rid" element={<RunDetailPage />} />
          <Route path="milestones" element={<MilestonesPage />} />
          <Route path="plans/:planId" element={<PlanDetailPage />} />
          <Route path="activity" element={<ActivityPage />} />
          <Route path="shared-steps" element={<SharedStepsPage />} />
          <Route path="fields" element={<FieldsPage />} />
        </Route>
        <Route path="admin/users" element={can(user, 'admin') ? <UsersPage /> : <Navigate to="/" />} />
        <Route path="settings" element={<SettingsPage />} />
        <Route path="login" element={<Navigate to="/" />} />
        <Route path="*" element={<div className="pad">Page not found. <Link to="/">Go to projects</Link></div>} />
      </Route>
    </Routes>
  )
}

function Shell() {
  const { user, logout } = useAuth()
  return (
    <div className="shell">
      <header className="topbar">
        <Link to="/" className="brand"><span className="brand-dot" aria-hidden="true" />Greenlight</Link>
        <nav className="topnav">
          <NavLink to="/" end>Projects</NavLink>
          {can(user, 'admin') && <NavLink to="/admin/users">Users</NavLink>}
          <NavLink to="/settings">Settings</NavLink>
        </nav>
        <div className="user">
          <span>{user!.name} <span className="role">{user!.role}</span></span>
          <button className="link" onClick={logout}>Sign out</button>
        </div>
      </header>
      <Outlet />
    </div>
  )
}

function ProjectLayout() {
  const { pid } = useParams()
  const { data: project, error } = useAsync(() => api.get<Project>(`/projects/${pid}`), [pid])
  const base = `/projects/${pid}`
  if (error) {
    return (
      <main className="content narrow">
        <div className="empty">
          <h2>You can't open this project</h2>
          <p>It doesn't exist, or you haven't been added to it yet. Ask a project lead or an admin to add you as a member.</p>
          <Link to="/">See your projects</Link>
        </div>
      </main>
    )
  }
  return (
    <div className="project-layout">
      <aside className="sidebar">
        <div className="sidebar-title" title={project?.name}>{project?.name ?? '…'}</div>
        <NavLink to={base} end>Overview</NavLink>
        <NavLink to={`${base}/cases`}>Test cases</NavLink>
        <NavLink to={`${base}/shared-steps`}>Shared steps</NavLink>
        <NavLink to={`${base}/runs`}>Test runs</NavLink>
        <NavLink to={`${base}/milestones`}>Milestones &amp; plans</NavLink>
        <NavLink to={`${base}/activity`}>Activity</NavLink>
        <NavLink to={`${base}/fields`}>Custom fields</NavLink>
      </aside>
      <main className="content">
        <Outlet />
      </main>
    </div>
  )
}
