// Typed client for the Greenlight REST API.

export type Role = 'viewer' | 'tester' | 'lead' | 'admin'
export type Status = 'untested' | 'passed' | 'failed' | 'blocked' | 'retest' | 'skipped'
export type ResultStatus = Exclude<Status, 'untested'>

export interface User {
  id: number; email: string; name: string; role: Role; is_active: boolean; created_at: string
  sso_linked: boolean; has_password: boolean; last_login_at: string | null
}
export interface AuthProviders { password_login: 'all' | 'admins' | 'off'; sso: { label: string; login_url: string } | null }
export interface Stats {
  total: number; untested: number; passed: number; failed: number; blocked: number; retest: number; skipped: number
  pass_rate: number; progress: number
}
export interface Project { id: number; name: string; description: string; is_archived: boolean; created_at: string; case_count: number; active_runs: number }
export interface Section { id: number; project_id: number; parent_id: number | null; name: string; description: string; sort_order: number }
export interface Step {
  content: string; expected: string
  /** Placeholder for a shared step set (in a case), or where a flattened step came from (in a test). */
  shared_step_id?: number; shared_title?: string; shared_steps?: Step[]
}
export type FieldType = 'text' | 'long_text' | 'number' | 'checkbox' | 'date' | 'dropdown' | 'multi_select' | 'url'
export type FieldValue = string | number | boolean | string[]
export interface CustomField {
  id: number; project_id: number; name: string; key: string; type: FieldType; description: string
  options: string[]; is_required: boolean; sort_order: number
}
export interface SharedStep {
  id: number; project_id: number; title: string; description: string; steps: Step[]; used_by: number
  cases?: { id: number; title: string }[]; updated_by_name: string | null; created_at: string; updated_at: string
}
export const FIELD_TYPES: { type: FieldType; label: string }[] = [
  { type: 'text', label: 'Text' }, { type: 'long_text', label: 'Long text' }, { type: 'number', label: 'Number' },
  { type: 'checkbox', label: 'Checkbox' }, { type: 'date', label: 'Date' }, { type: 'dropdown', label: 'Dropdown' },
  { type: 'multi_select', label: 'Multi-select' }, { type: 'url', label: 'Link (URL)' },
]
export interface Case {
  id: number; project_id: number; section_id: number | null; title: string; preconditions: string; steps: Step[]
  expected_result: string; priority: Priority; type: string; tags: string[]; refs: string; estimate: string
  is_automated: boolean; is_deleted: boolean; updated_by_name: string | null; created_at: string; updated_at: string
  custom_fields: Record<string, FieldValue>
}
export type Priority = 'low' | 'medium' | 'high' | 'critical'
export interface Milestone {
  id: number; project_id: number; name: string; description: string; due_date: string | null
  is_completed: boolean; completed_at: string | null; created_at: string; run_count: number; stats: Stats
}
export interface Run {
  id: number; project_id: number; milestone_id: number | null; milestone_name: string | null; plan_id: number | null
  plan_name: string | null; name: string; description: string; assigned_to: number | null; assigned_to_name: string | null
  is_completed: boolean; completed_at: string | null; created_at: string; stats: Stats
}
export interface Plan {
  id: number; project_id: number; milestone_id: number | null; milestone_name: string | null; name: string; description: string
  is_completed: boolean; completed_at: string | null; created_at: string; run_count: number; stats: Stats; runs?: Run[]
}
export interface Test {
  id: number; project_id: number; run_id: number; case_id: number; title: string; section_id: number | null; section_name: string | null
  priority: Priority; type: string; refs: string; is_automated: boolean; assigned_to: number | null
  assigned_to_name: string | null; status: Status; updated_at: string
  /** True when the content comes from the copy taken when the run closed. */
  frozen: boolean; case_deleted: boolean
  preconditions?: string; steps?: Step[]; expected_result?: string
  custom_fields?: Record<string, FieldValue>
}
export interface Result {
  id: number; test_id: number; run_id: number; run_name: string; case_id: number; status: ResultStatus; comment: string
  defects: string[]; version: string; elapsed: string; created_by_name: string | null; created_at: string
}
export interface Attachment {
  id: number; entity_type: string; entity_id: number; filename: string; content_type: string; size_bytes: number
  created_by_name: string | null; created_at: string
}
export interface AuditEntry {
  id: number; project_id: number | null; entity_type: string; entity_id: number; action: string; summary: string
  changes: Record<string, { from: unknown; to: unknown }> | Record<string, unknown>; user_name: string | null; created_at: string
}
export interface ApiToken { id: number; name: string; prefix: string; created_at: string; last_used_at: string | null; token?: string }
export interface DayActivity { date: string; passed: number; failed: number; blocked: number; retest: number; skipped: number }
export interface TesterActivity { user_id: number | null; name: string; total: number; passed: number; failed: number; blocked: number; retest: number; skipped: number }
export interface Dashboard {
  project: Project; days: number; open_run_stats: Stats; open_runs: Run[]; milestones: Milestone[]
  activity: DayActivity[]; testers: TesterActivity[]; cases_by_priority: Record<string, number>
  cases_by_type: Record<string, number>; automated_cases: number
}
export interface ImportIssue { row: number; message: string }
export interface ImportReport {
  dry_run: boolean; format: string; cases_found: number; created: number
  sections_to_create: string[]; sections_created: number; ignored_columns: string[]
  warnings: ImportIssue[]; errors: ImportIssue[]
  preview: { row: number; section: string; title: string; priority: string; type: string; steps: number }[]
}
export interface AppConfig { version: string; db_driver: string; jira_base_url: string; jira_push_enabled: boolean; max_upload_mb: number; sso_enabled: boolean; password_login: 'all' | 'admins' | 'off' }

export const PRIORITIES: Priority[] = ['low', 'medium', 'high', 'critical']
export const CASE_TYPES = ['functional', 'regression', 'smoke', 'acceptance', 'integration', 'performance', 'security', 'usability', 'other']
export const RESULT_STATUSES: ResultStatus[] = ['passed', 'failed', 'blocked', 'retest', 'skipped']

const TOKEN_KEY = 'greenlight.token'
export const getToken = () => localStorage.getItem(TOKEN_KEY)
export const setToken = (t: string | null) => (t ? localStorage.setItem(TOKEN_KEY, t) : localStorage.removeItem(TOKEN_KEY))

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

let onUnauthorized: () => void = () => {}
export const setUnauthorizedHandler = (fn: () => void) => { onUnauthorized = fn }

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  return (await requestFull<T>(method, path, body)).data
}

/** Sends a request and returns the parsed body plus the response headers. */
async function requestFull<T>(method: string, path: string, body?: unknown, okStatuses: number[] = []): Promise<{ data: T; headers: Headers }> {
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  let payload: BodyInit | undefined
  if (body instanceof FormData) payload = body
  else if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    payload = JSON.stringify(body)
  }
  const res = await fetch(`/api/v1${path}`, { method, headers, body: payload })
  if (res.status === 401 && path !== '/auth/login') onUnauthorized()
  if (!res.ok && !okStatuses.includes(res.status)) {
    let msg = res.statusText
    try { msg = (await res.json()).error || msg } catch { /* not JSON */ }
    throw new ApiError(res.status, msg)
  }
  if (res.status === 204) return { data: undefined as T, headers: res.headers }
  return { data: await res.json(), headers: res.headers }
}

export const api = {
  get: <T>(p: string) => request<T>('GET', p),
  post: <T>(p: string, b?: unknown) => request<T>('POST', p, b ?? {}),
  patch: <T>(p: string, b: unknown) => request<T>('PATCH', p, b),
  put: <T>(p: string, b: unknown) => request<T>('PUT', p, b),
  del: (p: string) => request<void>('DELETE', p),
  upload: <T>(p: string, form: FormData) => request<T>('POST', p, form),
  /** Paged list: returns items and the X-Total-Count header. */
  page: async <T>(p: string) => {
    const r = await requestFull<T[]>('GET', p)
    return { items: r.data, total: Number(r.headers.get('X-Total-Count') ?? r.data.length) }
  },
  /** Upload whose error statuses still carry a JSON body worth showing (e.g. an import report). */
  uploadReport: async <T>(p: string, form: FormData, okStatuses: number[]) => (await requestFull<T>('POST', p, form, okStatuses)).data,
}

/** Downloads an authenticated file (CSV export, attachment) through the browser. */
export async function downloadFile(path: string, fallbackName: string, open = false) {
  const res = await fetch(`/api/v1${path}`, { headers: { Authorization: `Bearer ${getToken()}` } })
  if (!res.ok) throw new ApiError(res.status, 'download failed')
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  if (open) {
    window.open(url, '_blank', 'noopener')
  } else {
    const a = document.createElement('a')
    a.href = url
    a.download = fallbackName
    a.click()
  }
  setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

export const can = (user: User | null, min: Role) => {
  const rank: Record<Role, number> = { viewer: 0, tester: 1, lead: 2, admin: 3 }
  return !!user && rank[user.role] >= rank[min]
}

export const fmtDate = (s: string | null | undefined) => (s ? new Date(s).toLocaleDateString() : '')
export const fmtDateTime = (s: string | null | undefined) => (s ? new Date(s).toLocaleString() : '')
