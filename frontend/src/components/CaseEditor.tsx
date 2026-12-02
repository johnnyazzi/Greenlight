import { useState } from 'react'
import { api, CASE_TYPES, PRIORITIES, type Case, type Section, type Step } from '../api'
import { ErrorBox, Modal, useSubmit } from './ui'

/** Indented section options for <select>, in tree order. */
export function sectionOptions(sections: Section[]) {
  const byParent = new Map<number | null, Section[]>()
  for (const s of sections) {
    const k = s.parent_id
    byParent.set(k, [...(byParent.get(k) ?? []), s])
  }
  const out: { id: number; label: string; depth: number }[] = []
  const walk = (parent: number | null, depth: number) => {
    for (const s of byParent.get(parent) ?? []) {
      out.push({ id: s.id, label: s.name, depth })
      walk(s.id, depth + 1)
    }
  }
  walk(null, 0)
  return out
}

export default function CaseEditor({ projectId, sections, initial, defaultSection, onClose, onSaved }: {
  projectId: number
  sections: Section[]
  initial: Case | null
  defaultSection?: number | null
  onClose: () => void
  onSaved: (c: Case) => void
}) {
  const [title, setTitle] = useState(initial?.title ?? '')
  const [sectionId, setSectionId] = useState<number | null>(initial?.section_id ?? defaultSection ?? null)
  const [priority, setPriority] = useState(initial?.priority ?? 'medium')
  const [type, setType] = useState(initial?.type ?? 'functional')
  const [preconditions, setPreconditions] = useState(initial?.preconditions ?? '')
  const [steps, setSteps] = useState<Step[]>(initial?.steps.length ? initial.steps : [{ content: '', expected: '' }])
  const [expected, setExpected] = useState(initial?.expected_result ?? '')
  const [tags, setTags] = useState(initial?.tags.join(', ') ?? '')
  const [refs, setRefs] = useState(initial?.refs ?? '')
  const [estimate, setEstimate] = useState(initial?.estimate ?? '')
  const [automated, setAutomated] = useState(initial?.is_automated ?? false)
  const [another, setAnother] = useState(false)
  const { busy, error, submit } = useSubmit()

  const setStep = (i: number, patch: Partial<Step>) => setSteps(steps.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const moveStep = (i: number, d: number) => {
    const j = i + d
    if (j < 0 || j >= steps.length) return
    const next = [...steps]
    ;[next[i], next[j]] = [next[j], next[i]]
    setSteps(next)
  }

  const save = () =>
    submit(async () => {
      const body = {
        title, section_id: sectionId ?? 0, priority, type, preconditions, steps, expected_result: expected,
        tags: tags.split(','), refs, estimate, is_automated: automated,
      }
      const saved = initial
        ? await api.patch<Case>(`/cases/${initial.id}`, body)
        : await api.post<Case>(`/projects/${projectId}/cases`, body)
      onSaved(saved)
      if (another && !initial) {
        setTitle('')
        setSteps([{ content: '', expected: '' }])
        setExpected('')
        setPreconditions('')
      } else {
        onClose()
      }
    })

  return (
    <Modal title={initial ? `Edit C${initial.id}` : 'New test case'} onClose={onClose} wide>
      <form onSubmit={(e) => { e.preventDefault(); save() }}>
        <ErrorBox error={error} />
        <label>Title<input value={title} onChange={(e) => setTitle(e.target.value)} required autoFocus maxLength={500} /></label>
        <div className="form-row">
          <label>Section
            <select value={sectionId ?? ''} onChange={(e) => setSectionId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">(No section)</option>
              {sectionOptions(sections).map((o) => <option key={o.id} value={o.id}>{'  '.repeat(o.depth) + o.label}</option>)}
            </select>
          </label>
          <label>Priority
            <select value={priority} onChange={(e) => setPriority(e.target.value as Case['priority'])}>
              {PRIORITIES.map((p) => <option key={p} value={p}>{p}</option>)}
            </select>
          </label>
          <label>Type
            <select value={type} onChange={(e) => setType(e.target.value)}>
              {CASE_TYPES.map((t) => <option key={t} value={t}>{t}</option>)}
            </select>
          </label>
          <label>Estimate<input value={estimate} onChange={(e) => setEstimate(e.target.value)} placeholder="e.g. 5m" /></label>
        </div>
        <label>Preconditions<textarea value={preconditions} onChange={(e) => setPreconditions(e.target.value)} rows={2} /></label>

        <fieldset className="steps">
          <legend>Steps</legend>
          {steps.map((s, i) => (
            <div key={i} className="step-edit">
              <span className="step-no">{i + 1}</span>
              <textarea aria-label={`Step ${i + 1} action`} placeholder="Action" value={s.content} onChange={(e) => setStep(i, { content: e.target.value })} rows={2} />
              <textarea aria-label={`Step ${i + 1} expected result`} placeholder="Expected result" value={s.expected} onChange={(e) => setStep(i, { expected: e.target.value })} rows={2} />
              <div className="step-tools">
                <button type="button" className="icon-btn small" onClick={() => moveStep(i, -1)} aria-label="Move step up">↑</button>
                <button type="button" className="icon-btn small" onClick={() => moveStep(i, 1)} aria-label="Move step down">↓</button>
                <button type="button" className="icon-btn small" onClick={() => setSteps(steps.filter((_, j) => j !== i))} aria-label="Remove step">×</button>
              </div>
            </div>
          ))}
          <button type="button" className="btn small secondary" onClick={() => setSteps([...steps, { content: '', expected: '' }])}>Add step</button>
        </fieldset>

        <label>Overall expected result<textarea value={expected} onChange={(e) => setExpected(e.target.value)} rows={2} /></label>
        <div className="form-row">
          <label>Tags<input value={tags} onChange={(e) => setTags(e.target.value)} placeholder="smoke, checkout" /></label>
          <label>References<input value={refs} onChange={(e) => setRefs(e.target.value)} placeholder="Requirement or story IDs, e.g. WEB-101" /></label>
        </div>
        <label className="check"><input type="checkbox" checked={automated} onChange={(e) => setAutomated(e.target.checked)} /> Automated</label>
        <div className="form-actions">
          {!initial && <label className="check"><input type="checkbox" checked={another} onChange={(e) => setAnother(e.target.checked)} /> Add another after saving</label>}
          <span className="spacer" />
          <button type="button" className="btn secondary" onClick={onClose}>Cancel</button>
          <button className="btn" disabled={busy}>{busy ? 'Saving…' : 'Save case'}</button>
        </div>
      </form>
    </Modal>
  )
}
