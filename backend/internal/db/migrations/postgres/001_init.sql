-- Greenlight schema for PostgreSQL.
-- Keep in step with ../sqlserver/001_init.sql: same tables, columns and indexes.
-- No ON DELETE CASCADE: SQL Server rejects multiple cascade paths, so the
-- application deletes child rows explicitly.

CREATE TABLE users (
    id            BIGSERIAL PRIMARY KEY,
    email         VARCHAR(255) NOT NULL,
    name          VARCHAR(255) NOT NULL,
    password_hash VARCHAR(255) NOT NULL,
    role          VARCHAR(20)  NOT NULL,
    is_active     BOOLEAN      NOT NULL,
    created_at    TIMESTAMPTZ  NOT NULL
);
CREATE UNIQUE INDEX ux_users_email ON users (email);

CREATE TABLE api_tokens (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT       NOT NULL REFERENCES users (id),
    name         VARCHAR(255) NOT NULL,
    token_hash   VARCHAR(64)  NOT NULL,
    token_prefix VARCHAR(16)  NOT NULL,
    created_at   TIMESTAMPTZ  NOT NULL,
    last_used_at TIMESTAMPTZ  NULL
);
CREATE UNIQUE INDEX ux_api_tokens_hash ON api_tokens (token_hash);

CREATE TABLE projects (
    id          BIGSERIAL PRIMARY KEY,
    name        VARCHAR(255) NOT NULL,
    description TEXT         NOT NULL,
    is_archived BOOLEAN      NOT NULL,
    created_by  BIGINT       NULL REFERENCES users (id),
    created_at  TIMESTAMPTZ  NOT NULL
);

CREATE TABLE sections (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    parent_id   BIGINT       NULL REFERENCES sections (id),
    name        VARCHAR(255) NOT NULL,
    description TEXT         NOT NULL,
    sort_order  INT          NOT NULL,
    created_at  TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_sections_project ON sections (project_id);

CREATE TABLE milestones (
    id           BIGSERIAL PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    name         VARCHAR(255) NOT NULL,
    description  TEXT         NOT NULL,
    due_date     TIMESTAMPTZ  NULL,
    is_completed BOOLEAN      NOT NULL,
    completed_at TIMESTAMPTZ  NULL,
    created_at   TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_milestones_project ON milestones (project_id);

CREATE TABLE test_cases (
    id              BIGSERIAL PRIMARY KEY,
    project_id      BIGINT       NOT NULL REFERENCES projects (id),
    section_id      BIGINT       NULL REFERENCES sections (id),
    title           VARCHAR(500) NOT NULL,
    preconditions   TEXT         NOT NULL,
    steps           TEXT         NOT NULL,
    expected_result TEXT         NOT NULL,
    priority        VARCHAR(20)  NOT NULL,
    case_type       VARCHAR(40)  NOT NULL,
    tags            VARCHAR(500) NOT NULL,
    refs            VARCHAR(500) NOT NULL,
    estimate        VARCHAR(50)  NOT NULL,
    is_automated    BOOLEAN      NOT NULL,
    is_deleted      BOOLEAN      NOT NULL,
    created_by      BIGINT       NULL REFERENCES users (id),
    updated_by      BIGINT       NULL REFERENCES users (id),
    created_at      TIMESTAMPTZ  NOT NULL,
    updated_at      TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_test_cases_project ON test_cases (project_id, is_deleted);
CREATE INDEX ix_test_cases_section ON test_cases (section_id);

CREATE TABLE test_plans (
    id           BIGSERIAL PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    milestone_id BIGINT       NULL REFERENCES milestones (id),
    name         VARCHAR(255) NOT NULL,
    description  TEXT         NOT NULL,
    is_completed BOOLEAN      NOT NULL,
    completed_at TIMESTAMPTZ  NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_test_plans_project ON test_plans (project_id);

CREATE TABLE test_runs (
    id           BIGSERIAL PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    milestone_id BIGINT       NULL REFERENCES milestones (id),
    plan_id      BIGINT       NULL REFERENCES test_plans (id),
    name         VARCHAR(255) NOT NULL,
    description  TEXT         NOT NULL,
    assigned_to  BIGINT       NULL REFERENCES users (id),
    is_completed BOOLEAN      NOT NULL,
    completed_at TIMESTAMPTZ  NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_test_runs_project ON test_runs (project_id);
CREATE INDEX ix_test_runs_plan ON test_runs (plan_id);
CREATE INDEX ix_test_runs_milestone ON test_runs (milestone_id);

CREATE TABLE tests (
    id          BIGSERIAL PRIMARY KEY,
    run_id      BIGINT      NOT NULL REFERENCES test_runs (id),
    case_id     BIGINT      NOT NULL REFERENCES test_cases (id),
    assigned_to BIGINT      NULL REFERENCES users (id),
    status      VARCHAR(20) NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX ux_tests_run_case ON tests (run_id, case_id);
CREATE INDEX ix_tests_case ON tests (case_id);

CREATE TABLE results (
    id         BIGSERIAL PRIMARY KEY,
    test_id    BIGINT       NOT NULL REFERENCES tests (id),
    status     VARCHAR(20)  NOT NULL,
    comment    TEXT         NOT NULL,
    defects    VARCHAR(500) NOT NULL,
    version    VARCHAR(100) NOT NULL,
    elapsed    VARCHAR(50)  NOT NULL,
    created_by BIGINT       NULL REFERENCES users (id),
    created_at TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_results_test ON results (test_id);
CREATE INDEX ix_results_created ON results (created_at);

CREATE TABLE attachments (
    id           BIGSERIAL PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    entity_type  VARCHAR(20)  NOT NULL,
    entity_id    BIGINT       NOT NULL,
    filename     VARCHAR(500) NOT NULL,
    content_type VARCHAR(255) NOT NULL,
    size_bytes   BIGINT       NOT NULL,
    storage_key  VARCHAR(255) NOT NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_attachments_entity ON attachments (entity_type, entity_id);

CREATE TABLE audit_log (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT      NULL,
    entity_type VARCHAR(30) NOT NULL,
    entity_id   BIGINT      NOT NULL,
    action      VARCHAR(40) NOT NULL,
    summary     VARCHAR(500) NOT NULL,
    changes     TEXT        NOT NULL,
    user_id     BIGINT      NULL REFERENCES users (id),
    created_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX ix_audit_entity ON audit_log (entity_type, entity_id);
CREATE INDEX ix_audit_project ON audit_log (project_id, created_at);
