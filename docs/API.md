# Greenlight REST API

Base URL: `https://<your-greenlight>/api/v1`. All bodies are JSON. Errors look like `{"error": "message"}`.

## Authentication

Send `Authorization: Bearer <token>` on every request. There are two kinds of token:

- **Session token:** returned by `POST /auth/login`. It expires after 12 hours. The web UI uses this.
- **API token:** starts with `glt_`. Create one under **Settings → API tokens** or with `POST /tokens`. It does not expire until revoked and acts with its owner's role. Use this for CI.

```bash
curl -X POST $GL/api/v1/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"me@company.com","password":"…"}'
# → {"token":"eyJ…","expires_at":"…","user":{…}}
```

With single sign-on, people sign in through `/api/v1/auth/oidc/login` in a browser. `GET /auth/providers` (no auth) tells a client which methods are on. Password sign-in can be limited by `GREENLIGHT_PASSWORD_LOGIN`; a correct password that isn't allowed returns `403`. API tokens always work.

Too many failed sign-ins return `429` with a `Retry-After` header (5 failures per email or 30 per IP in 15 minutes).

## Project access

Admins can see every project. Everyone else sees only projects whose member list includes them. Asking for anything in another project returns `404`. Only members (and admins) can be assigned runs or tests.

## Roles

| Role | Can do |
|---|---|
| viewer | Read everything |
| tester | + create/edit cases and sections, create/edit/close runs, add results, upload attachments |
| lead | + create/edit/delete projects, milestones, plans; delete runs and sections |
| admin | + manage users |

## Reporting automated test results (CI)

1. Create a run (or reuse one):

```bash
curl -X POST $GL/api/v1/projects/1/runs -H "Authorization: Bearer $GREENLIGHT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Nightly #512","case_ids":[101,102,103]}'
# or "include_all": true to add every case in the project
# → {"id": 42, …}
```

2. Post results by **case ID**:

```bash
curl -X POST $GL/api/v1/runs/42/results -H "Authorization: Bearer $GREENLIGHT_TOKEN" -H 'Content-Type: application/json' -d '{
  "add_missing": true,
  "results": [
    {"case_id": 101, "status": "passed", "elapsed": "2s", "version": "1.8.0"},
    {"case_id": 102, "status": "failed", "comment": "AssertionError: expected 200", "defects": ["WEB-42"]}
  ]}'
```

`status` is one of `passed`, `failed`, `blocked`, `retest`, `skipped`. Without `add_missing`, a case that is not in the run is rejected. The whole batch is one transaction: if any result is invalid, none is saved. Limit: 5000 results per request.

3. Optionally close the run: `POST /runs/42/close`.

## Endpoints

### Auth & users
| Method | Path | Notes |
|---|---|---|
| POST | `/auth/login` | `{email, password}` |
| GET | `/auth/me` | Current user |
| POST | `/auth/password` | `{current_password, new_password}` |
| GET | `/config` | Version, database driver, Jira settings |
| GET | `/users` | All users |
| POST | `/users` | admin · `{email, name, role, password}` |
| PATCH | `/users/{id}` | admin · `{name?, role?, is_active?, password?}` |
| GET/POST | `/tokens` | Your API tokens · POST `{name}` returns `token` once |
| DELETE | `/tokens/{id}` | Revoke |

### Projects
| Method | Path | Notes |
|---|---|---|
| GET | `/projects` | With `case_count`, `active_runs` |
| POST | `/projects` | lead · `{name, description}` |
| GET/PATCH/DELETE | `/projects/{id}` | PATCH `{name?, description?, is_archived?}`. DELETE removes everything in the project. |
| GET | `/projects/{id}/dashboard?days=14` | Data behind the overview page |
| GET | `/projects/{id}/activity` | Last 100 audit entries |
| GET | `/projects/{id}/members` | Users who can see the project |
| PUT | `/projects/{id}/members` | lead · `{user_ids}`: replaces the list. Leads cannot remove themselves. |

### Sections & cases
| Method | Path | Notes |
|---|---|---|
| GET/POST | `/projects/{id}/sections` | POST `{name, description?, parent_id?}` |
| PATCH | `/sections/{id}` | `{name?, description?, parent_id?, move_to_root?, sort_order?}` |
| DELETE | `/sections/{id}` | lead · also deletes subsections; their cases are soft-deleted |
| GET | `/projects/{id}/cases` | Filters: `section_id` (`none` = no section), `include_subsections=true`, `q`, `priority`, `type`, `tag`, `automated=true/false`. Paging: `limit` (1–1000) and `offset`; the total is in the `X-Total-Count` header. `summary=true` leaves out preconditions, steps and expected result. |
| GET | `/projects/{id}/cases/export.csv` | Same filters; CSV in the layout the importer reads |
| POST | `/projects/{id}/cases/import` | multipart: `file` (.csv, .xlsx or TestRail .xml, 10 MB / 5000 cases), `section_id` (optional parent), `dry_run=true` to preview. Returns a report with `errors`, `warnings`, `sections_to_create` and a `preview`. Any error blocks the import (`422`); nothing is written. |
| POST | `/projects/{id}/cases` | See case fields below |
| GET/PATCH/DELETE | `/cases/{id}` | DELETE is a soft delete; past results are kept |
| GET | `/cases/{id}/history` | Field-level change log |
| GET | `/cases/{id}/results` | Results from every run |

Case fields: `title` (required), `section_id`, `preconditions`, `steps` (`[{content, expected}]`), `expected_result`, `priority` (`low|medium|high|critical`), `type` (`functional|regression|smoke|acceptance|integration|performance|security|usability|other`), `tags` (string array), `refs`, `estimate`, `is_automated`.

### Custom fields
| Method | Path | Notes |
|---|---|---|
| GET | `/projects/{id}/fields` | Field definitions, in display order |
| POST | `/projects/{id}/fields` | lead · `{name, type, options?, description?, is_required?}`. `type` is `text`, `long_text`, `number`, `checkbox`, `date`, `dropdown`, `multi_select` or `url`. The returned `key` is derived from the name and never changes. |
| PATCH | `/fields/{id}` | lead · `{name?, description?, options?, is_required?, sort_order?}` (type and key are fixed) |
| DELETE | `/fields/{id}` | lead · also deletes the field's values on every case |

Cases carry `custom_fields: {"<key>": value}`. Value types: text, long_text, url and date are strings (`"2026-12-31"`); number is a number; checkbox is `true`/`false`; dropdown is one option; multi_select is a list of options. Option matching ignores case. When creating or updating a case, send only the keys you want to change; `null` clears a value. Required fields must be set on new cases and cannot be cleared, but older cases without a value can still be edited.

Filter cases with `cf_<key>=value`: exact for dropdown, multi_select (contains), number and date; `true`/`false` for checkbox; substring for text. `cf_<key>=none` finds cases with no value.

### Shared steps
| Method | Path | Notes |
|---|---|---|
| GET/POST | `/projects/{id}/shared-steps` | POST `{title, description?, steps}` (tester) |
| GET | `/shared-steps/{id}` | Includes `cases` that use it |
| PATCH | `/shared-steps/{id}` | `{title?, description?, steps?}`: every case using it changes |
| DELETE | `/shared-steps/{id}` | lead · cases that used it keep a plain copy of the steps |

To use shared steps in a case, put a placeholder in its `steps`: `{"shared_step_id": 7}`. Reading a case returns the placeholder with `shared_title` and `shared_steps` filled in. Tests (`GET /tests/{id}`), frozen runs, CSV export and Jira issues use the flattened list; each step that came from a shared set carries `shared_step_id` and `shared_title`.

### Milestones & plans
| Method | Path | Notes |
|---|---|---|
| GET/POST | `/projects/{id}/milestones` | POST `{name, description?, due_date?: "2026-12-31"}` |
| GET/PATCH/DELETE | `/milestones/{id}` | PATCH also takes `is_completed` |
| GET/POST | `/projects/{id}/plans` | POST `{name, description?, milestone_id?}` |
| GET/PATCH/DELETE | `/plans/{id}` | GET includes `runs`. PATCH `{is_completed: true}` closes all runs in the plan. DELETE removes its runs. |

### Runs, tests & results
| Method | Path | Notes |
|---|---|---|
| GET | `/projects/{id}/runs` | Filters: `status=open|completed`, `milestone_id`, `plan_id`, `standalone=true` |
| POST | `/projects/{id}/runs` | `{name, description?, milestone_id?, plan_id?, assigned_to?, include_all?, case_ids?}` |
| GET/PATCH/DELETE | `/runs/{id}` | PATCH `{name?, description?, milestone_id?, assigned_to?}` (0 clears a reference) |
| POST | `/runs/{id}/close` | Makes the run read-only |
| PUT | `/runs/{id}/cases` | `{case_ids}`: replace the run's cases. Removed cases lose their results. |
| GET | `/runs/{id}/tests` | Filters: `status`, `assigned_to` |
| POST | `/runs/{id}/results` | Bulk results by case ID (see above) |
| GET | `/runs/{id}/export.csv` | Each test with its latest result |
| GET/PATCH | `/tests/{id}` | PATCH `{assigned_to}` |
| GET/POST | `/tests/{id}/results` | POST `{status, comment?, defects?, version?, elapsed?, assigned_to?}` |
| POST | `/tests/{id}/jira-issue` | `{summary?, description?}` → `{key, url}` (needs Jira settings) |

Tests in a closed run have `frozen: true`. Their title, steps and other case fields come from the copy taken when the run closed. `GET /tests/{id}` includes `preconditions`, `steps` and `expected_result`.

Every run, plan and milestone includes `stats`: `{total, untested, passed, failed, blocked, retest, skipped, pass_rate, progress}`. The two percentages are 0–100.

### Attachments
| Method | Path | Notes |
|---|---|---|
| GET | `/attachments?entity_type=case&entity_id=5` | `entity_type` is `case`, `result` or `run` |
| POST | `/attachments` | multipart form: `entity_type`, `entity_id`, `file` (25 MB max) |
| GET | `/attachments/{id}/download` | PNG/JPEG/GIF/WebP open inline; every other type downloads |
| DELETE | `/attachments/{id}` | |

## Import file format

The first row holds column names; matching ignores case. Unrecognised columns are listed in the report and skipped.

| Column (accepted names) | Notes |
|---|---|
| **Title** (Name, Test Case, Summary) | Required |
| Section (Folder) or Section Hierarchy (Section Path) | `Accounts > Sign in`; missing sections are created |
| Priority | low / medium / high / critical; also P0–P3, 1–4, Highest, Blocker, Major, Minor… |
| Type | functional, regression, smoke, …; TestRail names such as "Smoke & Sanity" are mapped |
| Preconditions | |
| Steps | Numbered lines (`1. …`, `2. …`) become separate steps; anything else is one step |
| Step Expected Results | Numbered to match Steps |
| Expected Result | Overall expected result. If it is numbered and there is no Step Expected Results column, it is matched to the steps. |
| Steps (Step) + Steps (Expected Result) | TestRail "separated steps" layout: one step per row; rows with an empty title add steps to the case above |
| Tags (Labels) | Comma or semicolon separated |
| References (Refs, Requirements) | |
| Estimate | |
| Automated (Automation Type) | yes/no; anything other than no/none/manual counts as automated |

CSV may be comma-, semicolon- or tab-separated and must be UTF-8 (Excel: *Save As → CSV UTF-8*). For Excel files only the first sheet is read. TestRail XML suite and section exports are read with their full section tree, separated steps, preconditions and automation type.
