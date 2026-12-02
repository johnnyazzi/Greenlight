import { useState } from 'react'
import type { SharedStep, Step } from '../api'

/**
 * Edits an ordered list of steps. When `shared` is given, shared step sets can be
 * inserted; they appear as locked blocks that can be moved or removed, and are
 * edited on the Shared steps page.
 */
export default function StepsEditor({ steps, onChange, shared }: {
  steps: Step[]; onChange: (s: Step[]) => void; shared?: SharedStep[]
}) {
  const [pick, setPick] = useState(0)
  const set = (i: number, patch: Partial<Step>) => onChange(steps.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const move = (i: number, d: number) => {
    const j = i + d
    if (j < 0 || j >= steps.length) return
    const next = [...steps]
    ;[next[i], next[j]] = [next[j], next[i]]
    onChange(next)
  }
  const insertShared = () => {
    const sh = shared?.find((x) => x.id === pick)
    if (!sh) return
    onChange([...steps.filter((s) => s.shared_step_id || s.content || s.expected), { content: '', expected: '', shared_step_id: sh.id, shared_title: sh.title, shared_steps: sh.steps }])
    setPick(0)
  }
  let n = 0
  return (
    <fieldset className="steps">
      <legend>Steps</legend>
      {steps.map((s, i) => {
        const tools = (
          <div className="step-tools">
            <button type="button" className="icon-btn small" onClick={() => move(i, -1)} aria-label="Move up">↑</button>
            <button type="button" className="icon-btn small" onClick={() => move(i, 1)} aria-label="Move down">↓</button>
            <button type="button" className="icon-btn small" onClick={() => onChange(steps.filter((_, j) => j !== i))} aria-label="Remove">×</button>
          </div>
        )
        if (s.shared_step_id) {
          const first = n + 1
          n += s.shared_steps?.length ?? 0
          return (
            <div key={i} className="step-edit shared-block">
              <span className="step-no">{first}{n > first && `–${n}`}</span>
              <div className="shared-body">
                <div><span className="badge small">Shared</span> <b>{s.shared_title}</b> <span className="muted small">· edit on the Shared steps page</span></div>
                <ol start={first}>{s.shared_steps?.map((x, k) => <li key={k}>{x.content}{x.expected && <span className="muted"> → {x.expected}</span>}</li>)}</ol>
              </div>
              {tools}
            </div>
          )
        }
        n++
        return (
          <div key={i} className="step-edit">
            <span className="step-no">{n}</span>
            <textarea aria-label={`Step ${n} action`} placeholder="Action" value={s.content} onChange={(e) => set(i, { content: e.target.value })} rows={2} />
            <textarea aria-label={`Step ${n} expected result`} placeholder="Expected result" value={s.expected} onChange={(e) => set(i, { expected: e.target.value })} rows={2} />
            {tools}
          </div>
        )
      })}
      <div className="steps-actions">
        <button type="button" className="btn small secondary" onClick={() => onChange([...steps, { content: '', expected: '' }])}>Add step</button>
        {shared && shared.length > 0 && (
          <span className="input-with-btn">
            <select value={pick} onChange={(e) => setPick(Number(e.target.value))} aria-label="Shared steps to insert">
              <option value={0}>Insert shared steps…</option>
              {shared.map((x) => <option key={x.id} value={x.id}>{x.title} ({x.steps.length} steps)</option>)}
            </select>
            <button type="button" className="btn small secondary" disabled={!pick} onClick={insertShared}>Insert</button>
          </span>
        )}
      </div>
    </fieldset>
  )
}
