package config

import (
	"strings"
	"testing"
)

func base(t *testing.T) {
	t.Setenv("GREENLIGHT_DATABASE_URL", "postgres://x")
	t.Setenv("GREENLIGHT_JWT_SECRET", "0123456789abcdef0123")
}

func TestSSODefaults(t *testing.T) {
	base(t)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.OIDC.Enabled() || c.PasswordLogin != "all" {
		t.Fatalf("without SSO: enabled=%v password=%s", c.OIDC.Enabled(), c.PasswordLogin)
	}

	t.Setenv("GREENLIGHT_ENTRA_TENANT_ID", "11111111-2222-3333-4444-555555555555")
	t.Setenv("GREENLIGHT_OIDC_CLIENT_ID", "app-id")
	t.Setenv("GREENLIGHT_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("GREENLIGHT_PUBLIC_URL", "https://greenlight.example.com/")
	t.Setenv("GREENLIGHT_OIDC_GROUP_ROLES", " aaaa-group = lead , Greenlight.Admin=admin ")
	// Single sign-on only by default: the first admin must be a real account.
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GREENLIGHT_ADMIN_EMAIL") {
		t.Fatalf("expected an error about the admin email, got %v", err)
	}
	t.Setenv("GREENLIGHT_ADMIN_EMAIL", " Jo.Admin@Example.com ")
	c, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.OIDC.Issuer != "https://login.microsoftonline.com/11111111-2222-3333-4444-555555555555/v2.0" ||
		c.PublicURL != "https://greenlight.example.com" || c.PasswordLogin != "off" || !c.SSOOnly() || c.AdminEmail != "jo.admin@example.com" || c.OIDC.DefaultRole != "tester" ||
		!c.OIDC.AutoCreate || c.OIDC.GroupRoles["aaaa-group"] != "lead" || c.OIDC.GroupRoles["Greenlight.Admin"] != "admin" {
		t.Fatalf("entra config: %+v public=%s password=%s", c.OIDC, c.PublicURL, c.PasswordLogin)
	}
	// The admins-only fallback can still be chosen, and then the default admin email is fine.
	t.Setenv("GREENLIGHT_ADMIN_EMAIL", "")
	t.Setenv("GREENLIGHT_PASSWORD_LOGIN", "admins")
	if c, err = Load(); err != nil || c.SSOOnly() {
		t.Fatalf("admins mode: %v sso-only=%v", err, c.SSOOnly())
	}
}

func TestSSOConfigErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"missing secret":     {map[string]string{"GREENLIGHT_OIDC_ISSUER": "https://idp", "GREENLIGHT_OIDC_CLIENT_ID": "a", "GREENLIGHT_PUBLIC_URL": "https://g"}, "CLIENT_SECRET"},
		"missing public url": {map[string]string{"GREENLIGHT_OIDC_ISSUER": "https://idp", "GREENLIGHT_OIDC_CLIENT_ID": "a", "GREENLIGHT_OIDC_CLIENT_SECRET": "s"}, "PUBLIC_URL"},
		"bad mapping":        {map[string]string{"GREENLIGHT_OIDC_GROUP_ROLES": "group=superuser"}, "GROUP_ROLES"},
		"bad default role":   {map[string]string{"GREENLIGHT_OIDC_DEFAULT_ROLE": "owner"}, "DEFAULT_ROLE"},
		"lockout":            {map[string]string{"GREENLIGHT_PASSWORD_LOGIN": "off"}, "nobody could sign in"},
		"bad password mode":  {map[string]string{"GREENLIGHT_PASSWORD_LOGIN": "sometimes"}, "PASSWORD_LOGIN"},
	} {
		t.Run(name, func(t *testing.T) {
			base(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error mentioning %s", err, tc.want)
			}
		})
	}
}
