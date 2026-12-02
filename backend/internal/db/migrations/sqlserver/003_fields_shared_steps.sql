-- Custom case fields and shared steps.
-- Keep in step with ../postgres/003_fields_shared_steps.sql.

CREATE TABLE custom_fields (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    name        NVARCHAR(100) NOT NULL,
    field_key   NVARCHAR(60)  NOT NULL,
    field_type  NVARCHAR(20)  NOT NULL,
    description NVARCHAR(MAX)        NOT NULL,
    options     NVARCHAR(MAX)        NOT NULL,
    is_required BIT          NOT NULL,
    sort_order  INT          NOT NULL,
    created_at  DATETIME2    NOT NULL
);
CREATE UNIQUE INDEX ux_custom_fields_key ON custom_fields (project_id, field_key);

-- One row per value (multi-select fields have several rows).
CREATE TABLE case_field_values (
    id       BIGINT IDENTITY(1,1) PRIMARY KEY,
    case_id  BIGINT NOT NULL REFERENCES test_cases (id),
    field_id BIGINT NOT NULL REFERENCES custom_fields (id),
    value    NVARCHAR(MAX)  NOT NULL
);
CREATE INDEX ix_case_field_values_case ON case_field_values (case_id);
CREATE INDEX ix_case_field_values_field ON case_field_values (field_id);

CREATE TABLE shared_steps (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    title       NVARCHAR(255) NOT NULL,
    description NVARCHAR(MAX)        NOT NULL,
    steps       NVARCHAR(MAX)        NOT NULL,
    created_by  BIGINT       NULL REFERENCES users (id),
    updated_by  BIGINT       NULL REFERENCES users (id),
    created_at  DATETIME2    NOT NULL,
    updated_at  DATETIME2    NOT NULL
);
CREATE INDEX ix_shared_steps_project ON shared_steps (project_id);

-- Which cases use which shared step sets (kept in sync when a case is saved).
CREATE TABLE case_shared_steps (
    case_id        BIGINT NOT NULL REFERENCES test_cases (id),
    shared_step_id BIGINT NOT NULL REFERENCES shared_steps (id),
    PRIMARY KEY (case_id, shared_step_id)
);
CREATE INDEX ix_case_shared_steps_shared ON case_shared_steps (shared_step_id);
