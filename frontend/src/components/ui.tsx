import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { api, downloadFile, fmtDateTime, type Attachment, type Status, type Stats } from '../api'
import { useAuth } from '../auth'

/** Loads data and exposes reload; errors are surfaced as a string. */
export function useAsync<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(fn, deps)
  const reload = useCallback(() => {
    setLoading(true)
    return run()
      .then((d) => { setData(d); setError(null) })
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }, [run])
  useEffect(() => { reload() }, [reload])
  return { data, error, loading, reload, setData }
}

export function Loading() {
  return <div className="muted pad">Loading…</div>
}

export function ErrorBox({ error }: { error: string | null }) {
  if (!error) return null
  return <div className="error" role="alert">{error}</div>
}

export function PageHeader({ title, sub, actions }: { title: ReactNode; sub?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="page-header">
      <div>
        <h1>{title}</h1>
        {sub && <div className="muted">{sub}</div>}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </div>
  )
}

export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`modal ${wide ? 'wide' : ''}`} role="dialog" aria-modal="true" aria-label={title}>
        <div className="modal-head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Close">×</button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>
  )
}

/** Runs an async submit handler with busy + error state. */
export function useSubmit() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    setError(null)
    try {
      await fn()
      return true
    } catch (e) {
      setError((e as Error).message)
      return false
    } finally {
      setBusy(false)
    }
  }
  return { busy, error, submit, setError }
}

// ---- statuses ----

export const STATUS_LABEL: Record<Status, string> = {
  passed: 'Passed', failed: 'Failed', blocked: 'Blocked', retest: 'Retest', skipped: 'Skipped', untested: 'Untested',
}
/** Icons pair with status colour so state is never carried by colour alone. */
export const STATUS_ICON: Record<Status, string> = {
  passed: '✓', failed: '✕', blocked: '⊘', retest: '↻', skipped: '»', untested: '○',
}
/** Stacking order: chosen so neighbouring segments stay distinguishable for colour-blind readers. */
export const STACK_ORDER: Exclude<Status, 'untested'>[] = ['passed', 'retest', 'skipped', 'blocked', 'failed']

export function StatusBadge({ status }: { status: Status }) {
  return (
    <span className={`badge status-${status}`}>
      <span aria-hidden="true">{STATUS_ICON[status]}</span> {STATUS_LABEL[status]}
    </span>
  )
}

/** Stacked horizontal bar of test statuses with a legend of counts. */
export function StatusBar({ stats, legend = true }: { stats: Stats; legend?: boolean }) {
  const total = stats.total || 1
  const segs = [...STACK_ORDER, 'untested' as const].filter((s) => stats[s] > 0)
  return (
    <div className="statusbar-wrap">
      <div className="statusbar" role="img" aria-label={segs.map((s) => `${stats[s]} ${STATUS_LABEL[s]}`).join(', ') || 'No tests'}>
        {segs.map((s) => (
          <div key={s} className={`seg fill-${s}`} style={{ flexGrow: stats[s] / total }} title={`${STATUS_LABEL[s]}: ${stats[s]} (${Math.round((stats[s] * 100) / total)}%)`} />
        ))}
      </div>
      {legend && (
        <div className="legend">
          {[...STACK_ORDER, 'untested' as const].map((s) => (
            <span key={s} className={stats[s] ? '' : 'faded'}>
              <i className={`swatch fill-${s}`} aria-hidden="true" />
              {STATUS_LABEL[s]} <b>{stats[s]}</b>
            </span>
          ))}
        </div>
      )}
    </div>
  )
}

export function ProgressSummary({ stats }: { stats: Stats }) {
  return (
    <span className="muted small">
      {stats.progress}% tested · {stats.pass_rate}% passed · {stats.total} tests
    </span>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}

// ---- defects ----

export function DefectLinks({ defects }: { defects: string[] }) {
  const { config } = useAuth()
  if (!defects.length) return null
  return (
    <span className="defects">
      {defects.map((d) => {
        const isUrl = /^https?:\/\//.test(d)
        const href = isUrl ? d : config?.jira_base_url && /^[A-Z][A-Z0-9_]+-\d+$/.test(d) ? `${config.jira_base_url}/browse/${d}` : null
        return href ? (
          <a key={d} href={href} target="_blank" rel="noopener noreferrer" className="defect">{isUrl ? 'link' : d}</a>
        ) : (
          <span key={d} className="defect">{d}</span>
        )
      })}
    </span>
  )
}

// ---- attachments ----

const fmtSize = (n: number) => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${(n / 1024).toFixed(1)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`)

export function Attachments({ entityType, entityId, canEdit }: { entityType: 'case' | 'result' | 'run'; entityId: number; canEdit: boolean }) {
  const { data, reload, error } = useAsync(() => api.get<Attachment[]>(`/attachments?entity_type=${entityType}&entity_id=${entityId}`), [entityType, entityId])
  const fileRef = useRef<HTMLInputElement>(null)
  const { busy, error: upErr, submit } = useSubmit()

  const upload = (files: FileList | null) => {
    if (!files?.length) return
    submit(async () => {
      for (const f of Array.from(files)) {
        const form = new FormData()
        form.append('entity_type', entityType)
        form.append('entity_id', String(entityId))
        form.append('file', f)
        await api.upload('/attachments', form)
      }
      await reload()
    })
    if (fileRef.current) fileRef.current.value = ''
  }

  return (
    <div className="attachments">
      <ErrorBox error={error || upErr} />
      {data?.map((a) => (
        <div key={a.id} className="attachment">
          <button className="link" onClick={() => downloadFile(`/attachments/${a.id}/download`, a.filename, a.content_type.startsWith('image/'))}>
            📎 {a.filename}
          </button>
          <span className="muted small">{fmtSize(a.size_bytes)} · {a.created_by_name} · {fmtDateTime(a.created_at)}</span>
          {canEdit && (
            <button className="icon-btn small" aria-label={`Delete ${a.filename}`} onClick={() => confirm(`Delete ${a.filename}?`) && api.del(`/attachments/${a.id}`).then(reload)}>×</button>
          )}
        </div>
      ))}
      {data && data.length === 0 && !canEdit && <span className="muted small">No attachments</span>}
      {canEdit && (
        <label className="btn small secondary">
          {busy ? 'Uploading…' : 'Attach files'}
          <input ref={fileRef} type="file" multiple hidden onChange={(e) => upload(e.target.files)} disabled={busy} />
        </label>
      )}
    </div>
  )
}
