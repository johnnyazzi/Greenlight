// Package config loads Greenlight settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	// Addr is the HTTP listen address, e.g. ":8080".
	Addr string
	// DBDriver is "postgres" or "sqlserver".
	DBDriver string
	// DatabaseURL is the driver-specific connection string.
	DatabaseURL string
	// JWTSecret signs login session tokens.
	JWTSecret string
	// DataDir holds uploaded attachments.
	DataDir string
	// StaticDir, when set, is served as the web UI (the built React app).
	StaticDir string
	// MaxUploadMB caps the size of a single attachment.
	MaxUploadMB int64
	// TrustProxy uses X-Forwarded-For / X-Real-IP as the client address. Only enable
	// it behind a reverse proxy that sets those headers, or clients can spoof their IP.
	TrustProxy bool

	// Bootstrap admin, created only when the users table is empty.
	AdminEmail    string
	AdminPassword string

	Jira JiraConfig
	OIDC OIDCConfig

	// PublicURL is the address people use to reach Greenlight, e.g. https://greenlight.example.com.
	// Needed for single sign-on redirects.
	PublicURL string
	// PasswordLogin is "all", "admins" or "off". It defaults to "off" (single sign-on
	// only) when single sign-on is configured, and "all" otherwise.
	PasswordLogin string
}

// OIDCConfig configures single sign-on with an OpenID Connect provider such as
// Microsoft Entra ID.
type OIDCConfig struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	ButtonLabel  string
	// DefaultRole is given to new accounts, and to accounts whose groups match no mapping.
	DefaultRole string
	// AutoCreate creates an account the first time someone signs in.
	AutoCreate bool
	// GroupRoles maps group object ids or app role values (from the "groups" and
	// "roles" claims) to Greenlight roles.
	GroupRoles map[string]string
}

func (o OIDCConfig) Enabled() bool { return o.Issuer != "" && o.ClientID != "" }

type JiraConfig struct {
	BaseURL    string // e.g. https://yourcompany.atlassian.net
	Email      string
	APIToken   string
	ProjectKey string // default project for issues pushed from Greenlight
	IssueType  string
}

// PushEnabled reports whether Greenlight can create Jira issues itself.
func (j JiraConfig) PushEnabled() bool {
	return j.BaseURL != "" && j.Email != "" && j.APIToken != "" && j.ProjectKey != ""
}

func Load() (Config, error) {
	c := Config{
		Addr:          env("GREENLIGHT_ADDR", ":8080"),
		DBDriver:      strings.ToLower(env("GREENLIGHT_DB_DRIVER", "postgres")),
		DatabaseURL:   os.Getenv("GREENLIGHT_DATABASE_URL"),
		JWTSecret:     os.Getenv("GREENLIGHT_JWT_SECRET"),
		DataDir:       env("GREENLIGHT_DATA_DIR", "./data"),
		StaticDir:     os.Getenv("GREENLIGHT_STATIC_DIR"),
		AdminEmail:    strings.ToLower(strings.TrimSpace(env("GREENLIGHT_ADMIN_EMAIL", defaultAdminEmail))),
		AdminPassword: os.Getenv("GREENLIGHT_ADMIN_PASSWORD"),
		MaxUploadMB:   25,
		TrustProxy:    os.Getenv("GREENLIGHT_TRUST_PROXY") == "true",
		Jira: JiraConfig{
			BaseURL:    strings.TrimRight(os.Getenv("JIRA_BASE_URL"), "/"),
			Email:      os.Getenv("JIRA_EMAIL"),
			APIToken:   os.Getenv("JIRA_API_TOKEN"),
			ProjectKey: os.Getenv("JIRA_PROJECT_KEY"),
			IssueType:  env("JIRA_ISSUE_TYPE", "Bug"),
		},
	}
	c.PublicURL = strings.TrimRight(os.Getenv("GREENLIGHT_PUBLIC_URL"), "/")
	c.OIDC = OIDCConfig{
		Issuer:       strings.TrimRight(os.Getenv("GREENLIGHT_OIDC_ISSUER"), "/"),
		ClientID:     os.Getenv("GREENLIGHT_OIDC_CLIENT_ID"),
		ClientSecret: os.Getenv("GREENLIGHT_OIDC_CLIENT_SECRET"),
		ButtonLabel:  env("GREENLIGHT_OIDC_BUTTON_LABEL", "Sign in with Microsoft"),
		DefaultRole:  env("GREENLIGHT_OIDC_DEFAULT_ROLE", "tester"),
		AutoCreate:   env("GREENLIGHT_OIDC_AUTO_CREATE", "true") == "true",
		GroupRoles:   map[string]string{},
	}
	// Entra ID shortcut: a tenant id is enough to know the issuer.
	if t := os.Getenv("GREENLIGHT_ENTRA_TENANT_ID"); t != "" && c.OIDC.Issuer == "" {
		c.OIDC.Issuer = "https://login.microsoftonline.com/" + t + "/v2.0"
	}
	for _, pair := range strings.Split(os.Getenv("GREENLIGHT_OIDC_GROUP_ROLES"), ",") {
		if pair = strings.TrimSpace(pair); pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok || !validRole(strings.TrimSpace(v)) {
			return c, fmt.Errorf("GREENLIGHT_OIDC_GROUP_ROLES entry %q must look like <group id or app role>=<viewer|tester|lead|admin>", pair)
		}
		c.OIDC.GroupRoles[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if !validRole(c.OIDC.DefaultRole) {
		return c, fmt.Errorf("GREENLIGHT_OIDC_DEFAULT_ROLE must be viewer, tester, lead or admin")
	}
	c.PasswordLogin = os.Getenv("GREENLIGHT_PASSWORD_LOGIN")
	if c.PasswordLogin == "" {
		c.PasswordLogin = "all"
		if c.OIDC.Enabled() {
			c.PasswordLogin = "off" // people sign in only with single sign-on
		}
	}
	if c.PasswordLogin != "all" && c.PasswordLogin != "admins" && c.PasswordLogin != "off" {
		return c, fmt.Errorf("GREENLIGHT_PASSWORD_LOGIN must be all, admins or off")
	}
	if c.OIDC.Enabled() {
		if c.OIDC.ClientSecret == "" {
			return c, fmt.Errorf("GREENLIGHT_OIDC_CLIENT_SECRET is required when single sign-on is configured")
		}
		if !strings.HasPrefix(c.PublicURL, "http://") && !strings.HasPrefix(c.PublicURL, "https://") {
			return c, fmt.Errorf("GREENLIGHT_PUBLIC_URL (e.g. https://greenlight.example.com) is required for single sign-on")
		}
		// With no passwords, the first admin gets in by signing in with an
		// organisation account whose email matches GREENLIGHT_ADMIN_EMAIL.
		if c.PasswordLogin == "off" && (os.Getenv("GREENLIGHT_ADMIN_EMAIL") == "" || c.AdminEmail == defaultAdminEmail) {
			return c, fmt.Errorf("with single sign-on only, set GREENLIGHT_ADMIN_EMAIL to the Microsoft (single sign-on) email of your first administrator")
		}
	} else if c.PasswordLogin != "all" {
		return c, fmt.Errorf("GREENLIGHT_PASSWORD_LOGIN=%s needs single sign-on to be configured, or nobody could sign in", c.PasswordLogin)
	}

	switch c.DBDriver {
	case "postgres", "postgresql":
		c.DBDriver = "postgres"
	case "sqlserver", "mssql":
		c.DBDriver = "sqlserver"
	default:
		return c, fmt.Errorf("GREENLIGHT_DB_DRIVER must be postgres or sqlserver, got %q", c.DBDriver)
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("GREENLIGHT_DATABASE_URL is required")
	}
	if len(c.JWTSecret) < 16 {
		return c, fmt.Errorf("GREENLIGHT_JWT_SECRET must be set to at least 16 characters")
	}
	return c, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

const defaultAdminEmail = "admin@greenlight.local"

// SSOOnly reports whether people can sign in only with single sign-on.
func (c Config) SSOOnly() bool { return c.OIDC.Enabled() && c.PasswordLogin == "off" }

func validRole(r string) bool {
	switch r {
	case "viewer", "tester", "lead", "admin":
		return true
	}
	return false
}
