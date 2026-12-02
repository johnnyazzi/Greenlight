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

### Sections & cases
| Method | Path | Notes |
|---|---|---|
| GET/POST | `/projects/{id}/sections` | POST `{name, description?, parent_id?}` |
| PATCH | `/sections/{id}` | `{name?, description?, parent_id?, move_to_root?, sort_order?}` |
| DELETE | `/sections/{id}` | lead · also deletes subsections; their cases are soft-deleted |
| GET | `/projects/{id}/cases` | Filters: `section_id`, `q`, `priority`, `type`, `tag`, `automated=true/false` |
| POST | `/projects/{id}/cases` | See case fields below |
| GET/PATCH/DELETE | `/cases/{id}` | DELETE is a soft delete; past results are kept |
| GET | `/cases/{id}/history` | Field-level change log |
| GET | `/cases/{id}/results` | Results from every run |

Case fields: `title` (required), `section_id`, `preconditions`, `steps` (`[{content, expected}]`), `expected_result`, `priority` (`low|medium|high|critical`), `type` (`functional|regression|smoke|acceptance|integration|performance|security|usability|other`), `tags` (string array), `refs`, `estimate`, `is_automated`.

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

Every run, plan and milestone includes `stats`: `{total, untested, passed, failed, blocked, retest, skipped, pass_rate, progress}`. The two percentages are 0–100.

### Attachments
| Method | Path | Notes |
|---|---|---|
| GET | `/attachments?entity_type=case&entity_id=5` | `entity_type` is `case`, `result` or `run` |
| POST | `/attachments` | multipart form: `entity_type`, `entity_id`, `file` (25 MB max) |
| GET | `/attachments/{id}/download` | PNG/JPEG/GIF/WebP open inline; every other type downloads |
| DELETE | `/attachments/{id}` | |
