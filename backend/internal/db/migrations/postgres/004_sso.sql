-- Single sign-on: link accounts to an identity provider subject.
-- Keep in step with ../sqlserver/004_sso.sql.

-- "<issuer>|<subject>" of the linked single sign-on identity; NULL for password-only accounts.
ALTER TABLE users ADD COLUMN external_subject VARCHAR(400) NULL;
ALTER TABLE users ADD COLUMN last_login_at TIMESTAMPTZ NULL;
-- Where the role came from: 'manual' (set by an admin), 'default' (SSO default role)
-- or 'sso' (granted by a group mapping, and removed again when the group is left).
ALTER TABLE users ADD COLUMN role_source VARCHAR(10) NOT NULL DEFAULT 'manual';
CREATE UNIQUE INDEX ux_users_external_subject ON users (external_subject) WHERE external_subject IS NOT NULL;
