-- Per-project access and frozen case content for closed runs.
-- Keep in step with ../sqlserver/002_members_snapshots.sql.

CREATE TABLE project_members (
    project_id BIGINT      NOT NULL REFERENCES projects (id),
    user_id    BIGINT      NOT NULL REFERENCES users (id),
    added_at   TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX ix_project_members_user ON project_members (user_id);

-- Existing installs: keep today's behaviour by giving every user access to every project.
INSERT INTO project_members (project_id, user_id, added_at)
SELECT p.id, u.id, p.created_at FROM projects p CROSS JOIN users u;

-- JSON copy of the case (title, steps, ...) taken when the run is closed.
ALTER TABLE tests ADD COLUMN case_snapshot TEXT NULL;
