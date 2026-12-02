-- Greenlight schema for Microsoft SQL Server (timestamps are stored in UTC).
-- Keep in step with ../postgres/001_init.sql: same tables, columns and indexes.
-- No ON DELETE CASCADE: SQL Server rejects multiple cascade paths, so the
-- application deletes child rows explicitly.

CREATE TABLE users (
    id            BIGINT IDENTITY(1,1) PRIMARY KEY,
    email         NVARCHAR(255) NOT NULL,
    name          NVARCHAR(255) NOT NULL,
    password_hash NVARCHAR(255) NOT NULL,
    role          NVARCHAR(20)  NOT NULL,
    is_active     BIT          NOT NULL,
    created_at    DATETIME2    NOT NULL
);
CREATE UNIQUE INDEX ux_users_email ON users (email);

CREATE TABLE api_tokens (
    id           BIGINT IDENTITY(1,1) PRIMARY KEY,
    user_id      BIGINT       NOT NULL REFERENCES users (id),
    name         NVARCHAR(255) NOT NULL,
    token_hash   NVARCHAR(64)  NOT NULL,
    token_prefix NVARCHAR(16)  NOT NULL,
    created_at   DATETIME2    NOT NULL,
    last_used_at DATETIME2    NULL
);
CREATE UNIQUE INDEX ux_api_tokens_hash ON api_tokens (token_hash);

CREATE TABLE projects (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    name        NVARCHAR(255) NOT NULL,
    description NVARCHAR(MAX)        NOT NULL,
    is_archived BIT          NOT NULL,
    created_by  BIGINT       NULL REFERENCES users (id),
    created_at  DATETIME2    NOT NULL
);

CREATE TABLE sections (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    parent_id   BIGINT       NULL REFERENCES sections (id),
    name        NVARCHAR(255) NOT NULL,
    description NVARCHAR(MAX)        NOT NULL,
    sort_order  INT          NOT NULL,
    created_at  DATETIME2    NOT NULL
);
CREATE INDEX ix_sections_project ON sections (project_id);

CREATE TABLE milestones (
    id           BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    name         NVARCHAR(255) NOT NULL,
    description  NVARCHAR(MAX)        NOT NULL,
    due_date     DATETIME2    NULL,
    is_completed BIT          NOT NULL,
    completed_at DATETIME2    NULL,
    created_at   DATETIME2    NOT NULL
);
CREATE INDEX ix_milestones_project ON milestones (project_id);

CREATE TABLE test_cases (
    id              BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id      BIGINT       NOT NULL REFERENCES projects (id),
    section_id      BIGINT       NULL REFERENCES sections (id),
    title           NVARCHAR(500) NOT NULL,
    preconditions   NVARCHAR(MAX)        NOT NULL,
    steps           NVARCHAR(MAX)        NOT NULL,
    expected_result NVARCHAR(MAX)        NOT NULL,
    priority        NVARCHAR(20)  NOT NULL,
    case_type       NVARCHAR(40)  NOT NULL,
    tags            NVARCHAR(500) NOT NULL,
    refs            NVARCHAR(500) NOT NULL,
    estimate        NVARCHAR(50)  NOT NULL,
    is_automated    BIT          NOT NULL,
    is_deleted      BIT          NOT NULL,
    created_by      BIGINT       NULL REFERENCES users (id),
    updated_by      BIGINT       NULL REFERENCES users (id),
    created_at      DATETIME2    NOT NULL,
    updated_at      DATETIME2    NOT NULL
);
CREATE INDEX ix_test_cases_project ON test_cases (project_id, is_deleted);
CREATE INDEX ix_test_cases_section ON test_cases (section_id);

CREATE TABLE test_plans (
    id           BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    milestone_id BIGINT       NULL REFERENCES milestones (id),
    name         NVARCHAR(255) NOT NULL,
    description  NVARCHAR(MAX)        NOT NULL,
    is_completed BIT          NOT NULL,
    completed_at DATETIME2    NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   DATETIME2    NOT NULL
);
CREATE INDEX ix_test_plans_project ON test_plans (project_id);

CREATE TABLE test_runs (
    id           BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    milestone_id BIGINT       NULL REFERENCES milestones (id),
    plan_id      BIGINT       NULL REFERENCES test_plans (id),
    name         NVARCHAR(255) NOT NULL,
    description  NVARCHAR(MAX)        NOT NULL,
    assigned_to  BIGINT       NULL REFERENCES users (id),
    is_completed BIT          NOT NULL,
    completed_at DATETIME2    NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   DATETIME2    NOT NULL
);
CREATE INDEX ix_test_runs_project ON test_runs (project_id);
CREATE INDEX ix_test_runs_plan ON test_runs (plan_id);
CREATE INDEX ix_test_runs_milestone ON test_runs (milestone_id);

CREATE TABLE tests (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    run_id      BIGINT      NOT NULL REFERENCES test_runs (id),
    case_id     BIGINT      NOT NULL REFERENCES test_cases (id),
    assigned_to BIGINT      NULL REFERENCES users (id),
    status      NVARCHAR(20) NOT NULL,
    updated_at  DATETIME2   NOT NULL
);
CREATE UNIQUE INDEX ux_tests_run_case ON tests (run_id, case_id);
CREATE INDEX ix_tests_case ON tests (case_id);

CREATE TABLE results (
    id         BIGINT IDENTITY(1,1) PRIMARY KEY,
    test_id    BIGINT       NOT NULL REFERENCES tests (id),
    status     NVARCHAR(20)  NOT NULL,
    comment    NVARCHAR(MAX)        NOT NULL,
    defects    NVARCHAR(500) NOT NULL,
    version    NVARCHAR(100) NOT NULL,
    elapsed    NVARCHAR(50)  NOT NULL,
    created_by BIGINT       NULL REFERENCES users (id),
    created_at DATETIME2    NOT NULL
);
CREATE INDEX ix_results_test ON results (test_id);
CREATE INDEX ix_results_created ON results (created_at);

CREATE TABLE attachments (
    id           BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id   BIGINT       NOT NULL REFERENCES projects (id),
    entity_type  NVARCHAR(20)  NOT NULL,
    entity_id    BIGINT       NOT NULL,
    filename     NVARCHAR(500) NOT NULL,
    content_type NVARCHAR(255) NOT NULL,
    size_bytes   BIGINT       NOT NULL,
    storage_key  NVARCHAR(255) NOT NULL,
    created_by   BIGINT       NULL REFERENCES users (id),
    created_at   DATETIME2    NOT NULL
);
CREATE INDEX ix_attachments_entity ON attachments (entity_type, entity_id);

CREATE TABLE audit_log (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id  BIGINT      NULL,
    entity_type NVARCHAR(30) NOT NULL,
    entity_id   BIGINT      NOT NULL,
    action      NVARCHAR(40) NOT NULL,
    summary     NVARCHAR(500) NOT NULL,
    changes     NVARCHAR(MAX)       NOT NULL,
    user_id     BIGINT      NULL REFERENCES users (id),
    created_at  DATETIME2   NOT NULL
);
CREATE INDEX ix_audit_entity ON audit_log (entity_type, entity_id);
CREATE INDEX ix_audit_project ON audit_log (project_id, created_at);
