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
}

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
		AdminEmail:    env("GREENLIGHT_ADMIN_EMAIL", "admin@greenlight.local"),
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
