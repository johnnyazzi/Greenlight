-- Single sign-on: link accounts to an identity provider subject.
-- Keep in step with ../postgres/004_sso.sql.

-- "<issuer>|<subject>" of the linked single sign-on identity; NULL for password-only accounts.
ALTER TABLE users ADD external_subject NVARCHAR(400) NULL;
ALTER TABLE users ADD last_login_at DATETIME2 NULL;
-- Where the role came from: 'manual' (set by an admin), 'default' (SSO default role)
-- or 'sso' (granted by a group mapping, and removed again when the group is left).
ALTER TABLE users ADD role_source NVARCHAR(10) NOT NULL DEFAULT 'manual';
-- Filtered so that many accounts can have no link (a plain unique index allows one NULL).
CREATE UNIQUE INDEX ux_users_external_subject ON users (external_subject) WHERE external_subject IS NOT NULL;
