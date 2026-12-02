import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, can, type Project } from '../api'
import { useAuth } from '../auth'
import { Empty, ErrorBox, Loading, Modal, PageHeader, useAsync, useSubmit } from '../components/ui'
import MembersDialog from '../components/Members'

export default function ProjectsPage() {
  const { user } = useAuth()
  const { data, error, reload } = useAsync(() => api.get<Project[]>('/projects'), [])
  const [editing, setEditing] = useState<Project | 'new' | null>(null)
  const [membersOf, setMembersOf] = useState<Project | null>(null)
  const [showArchived, setShowArchived] = useState(false)
  const isLead = can(user, 'lead')
  const visible = data?.filter((p) => showArchived || !p.is_archived)

  return (
    <main className="content narrow">
      <PageHeader
        title="Projects"
        actions={isLead && <button className="btn" onClick={() => setEditing('new')}>New project</button>}
      />
      <ErrorBox error={error} />
      {!data ? <Loading /> : visible!.length === 0 ? (
        <Empty>{user!.role === 'admin' || isLead ? 'No projects yet.' : 'You have not been added to any projects yet. Ask a lead or admin to add you.'}{isLead && ' Create one to start writing test cases.'}</Empty>
      ) : (
        <div className="cards">
          {visible!.map((p) => (
            <div key={p.id} className={`card project-card ${p.is_archived ? 'archived' : ''}`}>
              <Link to={`/projects/${p.id}`} className="project-name">{p.name}</Link>
              {p.is_archived && <span className="badge">Archived</span>}
              <p className="muted">{p.description || 'No description'}</p>
              <div className="small">
                <Link to={`/projects/${p.id}/cases`}>{p.case_count} cases</Link> · <Link to={`/projects/${p.id}/runs`}>{p.active_runs} active runs</Link>
              </div>
              {isLead && (
                <div className="card-actions">
                  <button className="link small" onClick={() => setEditing(p)}>Edit</button>
                  <button className="link small" onClick={() => setMembersOf(p)}>Members</button>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
      {data?.some((p) => p.is_archived) && (
        <label className="check"><input type="checkbox" checked={showArchived} onChange={(e) => setShowArchived(e.target.checked)} /> Show archived projects</label>
      )}
      {membersOf && <MembersDialog projectId={membersOf.id} projectName={membersOf.name} onClose={() => setMembersOf(null)} />}
      {editing && <ProjectForm project={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={reload} />}
    </main>
  )
}

function ProjectForm({ project, onClose, onSaved }: { project: Project | null; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(project?.name ?? '')
  const [description, setDescription] = useState(project?.description ?? '')
  const [archived, setArchived] = useState(project?.is_archived ?? false)
  const { busy, error, submit } = useSubmit()
  const navigate = useNavigate()

  const save = () =>
    submit(async () => {
      if (project) {
        await api.patch(`/projects/${project.id}`, { name, description, is_archived: archived })
        onSaved()
        onClose()
      } else {
        const p = await api.post<Project>('/projects', { name, description })
        navigate(`/projects/${p.id}`)
      }
    })

  const remove = () =>
    confirm(`Delete "${project!.name}" and ALL of its cases, runs and results? This cannot be undone.`) &&
    submit(async () => {
      await api.del(`/projects/${project!.id}`)
      onSaved()
      onClose()
    })

  return (
    <Modal title={project ? 'Edit project' : 'New project'} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Name<input value={name} onChange={(e) => setName(e.target.value)} required autoFocus /></label>
        <label>Description<textarea value={description} onChange={(e) => setDescription(e.target.value)} rows={3} /></label>
        {project && <label className="check"><input type="checkbox" checked={archived} onChange={(e) => setArchived(e.target.checked)} /> Archived</label>}
        <div className="form-actions">
          {project && <button type="button" className="btn danger" onClick={remove} disabled={busy}>Delete project</button>}
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy}>Save</button>
        </div>
      </form>
    </Modal>
  )
}
