# Greenlight

Greenlight is a self-hosted test case management system for QA teams. You use it to write and organise test cases, run them, record results, and track release readiness.

- **Backend:** Go (chi router, `database/sql`)
- **Frontend:** React 18 + TypeScript (Vite)
- **Database:** **PostgreSQL** or **Microsoft SQL Server**, chosen with a single setting

## Features

| Area | What you get |
|---|---|
| **Test case management** | Projects, nested sections, and cases with preconditions, ordered steps (action + expected result), priority, type, tags, references, estimates and an automated flag. You can search and filter by text, priority, type and tag. Large repositories load in pages. |
| **Custom fields** | Each project can add its own case fields: text, long text, number, checkbox, date, dropdown, multi-select or link. They can be required on new cases. They appear in the case editor, case page and run execution, can be filtered on, are frozen with closed runs, and come along in CSV import/export (a column named after the field fills it). |
| **Shared steps** | Reusable step sequences (e.g. "Sign in as a customer") that you insert into cases. Editing them updates every case that uses them; closed runs keep the version that was tested. Deleting a set copies its steps into the cases that used it. |
| **Import & export** | Import cases from **CSV**, **Excel (.xlsx)** or a **TestRail XML export**, with a preview step that shows errors and warnings before anything is written. Missing sections are created from paths like `Accounts > Sign in`. Export any filtered set of cases to CSV in the same layout, so files round-trip. |
| **Test runs & execution** | Create a run from all cases or a hand-picked set, and assign it to a tester. Record Passed / Failed / Blocked / Retest / Skipped results with a comment, version, elapsed time and defects. Previous / next navigation and "Save & next" speed up execution. You can change a run's cases while it is open. Closing a run makes it read-only and **freezes a copy of each case**, so later edits don't rewrite what was tested. |
| **Milestones & test plans** | Milestones (releases or sprints) have due dates and an overdue flag. Test plans group several runs, for example one per browser. Progress rolls up from runs to plans to milestones. |
| **Dashboards & reports** | Each project has a dashboard: KPI tiles, combined status of active runs, results per day (stacked chart with a table view), results per tester, active runs, open milestones, and cases by priority. Any run exports to CSV. |
| **Single sign-on** | **Sign in with Microsoft Entra ID** (or any OpenID Connect provider). With it on, people sign in **only** with Microsoft (no Greenlight passwords). Accounts are created on first sign-in, and Entra app roles or groups can set Greenlight roles. See [docs/ENTRA_ID.md](docs/ENTRA_ID.md). |
| **Users, roles & access** | Email and password sign-in with four roles: **viewer** (read only), **tester** (write cases, run tests), **lead** (manage projects, plans, milestones, members and deletions), **admin** (manage users, see every project). Each project has a **member list**: only members can see it or be assigned its work. Repeated failed sign-ins are locked out for 15 minutes. |
| **Defect links (Jira)** | Defect IDs on results become Jira links. With API credentials set, **Push to Jira** files a bug pre-filled with the case steps and adds its key to the result. |
| **Attachments & history** | You can attach files (screenshots, logs) to cases, results and runs. Every case keeps a field-by-field change history, every project has an activity log, and each case lists its results from every run. |
| **REST API for automation** | Personal API tokens let CI post results in bulk by case ID (`add_missing` adds new cases to the run automatically). See [docs/API.md](docs/API.md). |

## Quick start (Docker)

```bash
cp .env.example .env        # then fill in GREENLIGHT_JWT_SECRET, GREENLIGHT_ADMIN_PASSWORD, DB_PASSWORD
```

With PostgreSQL:

```bash
docker compose --profile postgres up -d --build
```

Or with SQL Server:

```bash
docker compose --profile sqlserver up -d --build
```

Open http://localhost:8080 and sign in with `GREENLIGHT_ADMIN_EMAIL` / `GREENLIGHT_ADMIN_PASSWORD`. Add your team under **Users**, then add people to each project with the **Members** button. Only admins see projects they haven't been added to.

To move cases over from another tool, open **Test cases → Import**. A CSV template is linked in that dialog.

To try it with sample data (a "Web Shop" project with cases, runs and results):

```bash
python3 scripts/seed_demo.py --url http://localhost:8080 --password <admin password>
```

## Using an existing database server

Greenlight creates its own tables on startup (migrations in `backend/internal/db/migrations/<driver>/`). Point it at an **empty** database:

| Setting | PostgreSQL | SQL Server |
|---|---|---|
| `GREENLIGHT_DB_DRIVER` | `postgres` | `sqlserver` |
| `GREENLIGHT_DATABASE_URL` | `postgres://user:pass@host:5432/greenlight?sslmode=require` | `sqlserver://user:pass@host:1433?database=greenlight` |

URL-encode special characters in passwords (for example `!` becomes `%21`).

### All settings

| Variable | Default | Purpose |
|---|---|---|
| `GREENLIGHT_DB_DRIVER` | `postgres` | `postgres` or `sqlserver` |
| `GREENLIGHT_DATABASE_URL` | — (required) | Connection string |
| `GREENLIGHT_JWT_SECRET` | — (required, 16+ chars) | Signs login sessions |
| `GREENLIGHT_ADMIN_EMAIL` | `admin@greenlight.local` | First admin, created only when there are no users |
| `GREENLIGHT_ADMIN_PASSWORD` | `greenlight-admin` (with a warning) | Password for that admin |
| `GREENLIGHT_ADDR` | `:8080` | Listen address |
| `GREENLIGHT_PUBLIC_URL` | — | How people reach Greenlight, e.g. `https://greenlight.example.com`. Required for single sign-on. |
| `GREENLIGHT_ENTRA_TENANT_ID`, `GREENLIGHT_OIDC_CLIENT_ID`, `GREENLIGHT_OIDC_CLIENT_SECRET` | — | Turn on Sign in with Microsoft; see [docs/ENTRA_ID.md](docs/ENTRA_ID.md) for these and the other `GREENLIGHT_OIDC_*` settings |
| `GREENLIGHT_PASSWORD_LOGIN` | `all`, or `off` with SSO | Who may sign in with a password: `all`, `admins` (emergency fallback) or `off` (single sign-on only) |
| `GREENLIGHT_TRUST_PROXY` | `false` | Set to `true` only behind a reverse proxy (nginx, a load balancer) that sets `X-Forwarded-For`. The client IP is then read from that header for sign-in throttling. |
| `GREENLIGHT_DATA_DIR` | `./data` | Where attachments are stored. Back this up along with the database. |
| `GREENLIGHT_STATIC_DIR` | — | Folder with the built web UI (`frontend/dist`) |
| `JIRA_BASE_URL` | — | e.g. `https://yourco.atlassian.net`. Turns defect keys into links. |
| `JIRA_EMAIL`, `JIRA_API_TOKEN`, `JIRA_PROJECT_KEY` | — | Enable **Push to Jira** |
| `JIRA_ISSUE_TYPE` | `Bug` | Issue type for pushed issues |

## Development

Backend (needs Go 1.26+ and a database):

```bash
cd backend
export GREENLIGHT_DATABASE_URL="postgres://postgres:postgres@localhost:5432/greenlight?sslmode=disable"
export GREENLIGHT_JWT_SECRET=dev-secret-change-me GREENLIGHT_ADMIN_PASSWORD=admin12345
go run ./cmd/greenlight
```

Frontend (Node 20+), in another terminal. Vite proxies `/api` to `localhost:8080`:

```bash
cd frontend && npm install && npm run dev
```

Then open http://localhost:5173.

### Tests

The API integration test drives the whole workflow (auth, roles, cases, runs, results, attachments, API tokens, rollups, CSV, deletes) against a real, **empty** database. CI runs it on both databases.

```bash
cd backend
GREENLIGHT_TEST_DB_DRIVER=postgres GREENLIGHT_TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/gl_test?sslmode=disable" go test ./...
GREENLIGHT_TEST_DB_DRIVER=sqlserver GREENLIGHT_TEST_DATABASE_URL="sqlserver://sa:Pass%21word1@localhost:1433?database=gl_test" go test ./...
```

## Security notes

- **Project access** is enforced on the server for every endpoint. Requests for a project you are not a member of get `404`, so project ids are not revealed.
- **Sign-in throttling:** after 5 failed attempts for one email (or 30 from one IP) within 15 minutes, further attempts get `429` until the window passes. Unknown emails are throttled and timed the same as real ones, so the response doesn't reveal which accounts exist. The counters are in memory, so they reset on restart and are per server if you run several.
- **Upgrading from 1.0:** migration `002` gives every existing user access to every existing project, so nobody loses access on upgrade. Trim the member lists afterwards. Runs closed before the upgrade have no frozen copy; they still show the live case.

## How the two databases are supported

All queries are written once in portable SQL. The `db` package rewrites `?` placeholders to `$1` (Postgres) or `@p1` (SQL Server), and inserts use `RETURNING id` or `OUTPUT INSERTED.id` as appropriate. Pagination uses `OFFSET … FETCH`, which both databases support. Each database has its own migration folder with matching schemas. There are no `ON DELETE CASCADE` rules, because SQL Server rejects multiple cascade paths; the application deletes child rows explicitly, inside transactions.

## Project layout

```
backend/
  cmd/greenlight/          server entry point
  internal/api/            HTTP handlers + integration test
  internal/db/             dialect layer and migrations (postgres/, sqlserver/)
  internal/auth/           passwords, sessions, API tokens, roles
  internal/config/         environment settings
frontend/src/
  pages/                   one file per screen
  components/              shared UI, charts, case editor
scripts/seed_demo.py       sample data loader
docs/API.md                REST API reference
```
