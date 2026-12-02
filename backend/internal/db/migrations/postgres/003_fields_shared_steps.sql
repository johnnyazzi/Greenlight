-- Custom case fields and shared steps.
-- Keep in step with ../sqlserver/003_fields_shared_steps.sql.

CREATE TABLE custom_fields (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    name        VARCHAR(100) NOT NULL,
    field_key   VARCHAR(60)  NOT NULL,
    field_type  VARCHAR(20)  NOT NULL,
    description TEXT         NOT NULL,
    options     TEXT         NOT NULL,
    is_required BOOLEAN      NOT NULL,
    sort_order  INT          NOT NULL,
    created_at  TIMESTAMPTZ  NOT NULL
);
CREATE UNIQUE INDEX ux_custom_fields_key ON custom_fields (project_id, field_key);

-- One row per value (multi-select fields have several rows).
CREATE TABLE case_field_values (
    id       BIGSERIAL PRIMARY KEY,
    case_id  BIGINT NOT NULL REFERENCES test_cases (id),
    field_id BIGINT NOT NULL REFERENCES custom_fields (id),
    value    TEXT   NOT NULL
);
CREATE INDEX ix_case_field_values_case ON case_field_values (case_id);
CREATE INDEX ix_case_field_values_field ON case_field_values (field_id);

CREATE TABLE shared_steps (
    id          BIGSERIAL PRIMARY KEY,
    project_id  BIGINT       NOT NULL REFERENCES projects (id),
    title       VARCHAR(255) NOT NULL,
    description TEXT         NOT NULL,
    steps       TEXT         NOT NULL,
    created_by  BIGINT       NULL REFERENCES users (id),
    updated_by  BIGINT       NULL REFERENCES users (id),
    created_at  TIMESTAMPTZ  NOT NULL,
    updated_at  TIMESTAMPTZ  NOT NULL
);
CREATE INDEX ix_shared_steps_project ON shared_steps (project_id);

-- Which cases use which shared step sets (kept in sync when a case is saved).
CREATE TABLE case_shared_steps (
    case_id        BIGINT NOT NULL REFERENCES test_cases (id),
    shared_step_id BIGINT NOT NULL REFERENCES shared_steps (id),
    PRIMARY KEY (case_id, shared_step_id)
);
CREATE INDEX ix_case_shared_steps_shared ON case_shared_steps (shared_step_id);
