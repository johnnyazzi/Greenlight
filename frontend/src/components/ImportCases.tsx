import { useState } from 'react'
import { api, type ImportReport, type Section } from '../api'
import { sectionOptions } from './CaseEditor'
import { ErrorBox, Modal, useSubmit } from './ui'

const TEMPLATE = [
  'Section,Title,Priority,Type,Preconditions,Steps,Step Expected Results,Expected Result,Tags,References,Estimate,Automated',
  '"Accounts > Sign in",Sign in with valid credentials,high,functional,A user account exists,"1. Open the sign-in page\n2. Enter email and password\n3. Click Sign in","1. Form is shown\n2. Fields accept input\n3. Dashboard opens",,"smoke, auth",WEB-101,3m,no',
  '"Accounts > Sign in",Wrong password shows an error,medium,regression,,"1. Enter a wrong password\n2. Click Sign in",,An error message is shown and the user stays signed out,auth,WEB-102,,yes',
].join('\n')

function downloadTemplate() {
  const url = URL.createObjectURL(new Blob(['\ufeff' + TEMPLATE], { type: 'text/csv' }))
  const a = document.createElement('a')
  a.href = url
  a.download = 'greenlight-cases-template.csv'
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export default function ImportCases({ projectId, sections, onClose, onImported }: {
  projectId: number; sections: Section[]; onClose: () => void; onImported: () => void
}) {
  const [file, setFile] = useState<File | null>(null)
  const [parent, setParent] = useState(0)
  const [report, setReport] = useState<ImportReport | null>(null)
  const { busy, error, submit } = useSubmit()

  const send = (dryRun: boolean) =>
    submit(async () => {
      const form = new FormData()
      form.append('file', file!)
      form.append('dry_run', String(dryRun))
      if (parent) form.append('section_id', String(parent))
      const rep = await api.uploadReport<ImportReport>(`/projects/${projectId}/cases/import`, form, [422])
      setReport(rep)
      if (!dryRun && rep.created > 0) onImported()
    })

  const done = report && !report.dry_run && report.created > 0
  const canImport = report?.dry_run && report.errors.length === 0 && report.cases_found > 0

  return (
    <Modal title="Import test cases" onClose={onClose} wide>
      {done ? (
        <div>
          <div className="notice">
            Imported <b>{report.created}</b> test cases{report.sections_created > 0 && <> and created <b>{report.sections_created}</b> sections</>}.
          </div>
          <div className="form-actions"><span className="spacer" /><button className="btn" onClick={onClose}>Done</button></div>
        </div>
      ) : (
        <>
          <p className="muted small">
            Import from <b>CSV</b>, <b>Excel (.xlsx)</b> or a <b>TestRail XML export</b>. Sections are written as paths like{' '}
            <code>Accounts &gt; Sign in</code> and created if missing. Numbered steps (<code>1. …</code> on separate lines) become separate steps. Columns named after a custom field fill that field.{' '}
            <button className="link small" onClick={downloadTemplate}>Download a CSV template</button>
          </p>
          <ErrorBox error={error} />
          <div className="form-row">
            <label>File
              <input type="file" accept=".csv,.txt,.xlsx,.xml" onChange={(e) => { setFile(e.target.files?.[0] ?? null); setReport(null) }} />
            </label>
            <label>Put imported sections under
              <select value={parent} onChange={(e) => { setParent(Number(e.target.value)); setReport(null) }}>
                <option value={0}>(Top level)</option>
                {sectionOptions(sections).map((o) => <option key={o.id} value={o.id}>{'  '.repeat(o.depth) + o.label}</option>)}
              </select>
            </label>
          </div>

          {report && <ReportView report={report} />}

          <div className="form-actions">
            <span className="spacer" />
            <button className="btn secondary" onClick={onClose}>Cancel</button>
            <button className="btn secondary" disabled={!file || busy} onClick={() => send(true)}>{busy && !canImport ? 'Checking…' : 'Check file'}</button>
            <button className="btn" disabled={!canImport || busy} onClick={() => send(false)}>
              {busy && canImport ? 'Importing…' : canImport ? `Import ${report!.cases_found} cases` : 'Import'}
            </button>
          </div>
        </>
      )}
    </Modal>
  )
}

function ReportView({ report }: { report: ImportReport }) {
  return (
    <div className="import-report">
      <div className="row-head">
        <span>
          Found <b>{report.cases_found}</b> test cases ({report.format === 'testrail-xml' ? 'TestRail XML' : report.format.toUpperCase()})
          {report.sections_to_create.length > 0 && <> · <b>{report.sections_to_create.length}</b> new section{report.sections_to_create.length === 1 ? '' : 's'}</>}
        </span>
      </div>
      {report.errors.length > 0 && (
        <div className="error">
          <b>Fix these problems and check the file again — nothing has been imported:</b>
          <ul>{report.errors.slice(0, 20).map((e, i) => <li key={i}>{e.row > 0 && `Row ${e.row}: `}{e.message}</li>)}</ul>
          {report.errors.length > 20 && <div>…and {report.errors.length - 20} more</div>}
        </div>
      )}
      {report.warnings.length > 0 && (
        <details className="warnings">
          <summary>{report.warnings.length} warning{report.warnings.length > 1 && 's'} (the import can still go ahead)</summary>
          <ul>{report.warnings.map((w, i) => <li key={i}>{w.row > 0 && `Row ${w.row}: `}{w.message}</li>)}</ul>
        </details>
      )}
      {report.ignored_columns.length > 0 && (
        <p className="muted small">Columns not imported: {report.ignored_columns.join(', ')}</p>
      )}
      {report.sections_to_create.length > 0 && (
        <p className="small">New sections: {report.sections_to_create.slice(0, 15).join(' · ')}{report.sections_to_create.length > 15 && ' …'}</p>
      )}
      {report.preview.length > 0 && (
        <div className="preview-table">
          <table className="table compact">
            <thead><tr><th>Row</th><th>Section</th><th>Title</th><th>Priority</th><th>Type</th><th className="num">Steps</th></tr></thead>
            <tbody>
              {report.preview.map((p) => (
                <tr key={p.row}><td className="muted">{p.row}</td><td>{p.section || <span className="muted">—</span>}</td><td>{p.title}</td>
                  <td className="cap">{p.priority}</td><td className="cap">{p.type}</td><td className="num">{p.steps}</td></tr>
              ))}
            </tbody>
          </table>
          {report.cases_found > report.preview.length && <p className="muted small">Showing the first {report.preview.length} of {report.cases_found}.</p>}
        </div>
      )}
    </div>
  )
}
