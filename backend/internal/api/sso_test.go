package api

import (
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/johnnyazzi/greenlight/backend/internal/config"
	"github.com/johnnyazzi/greenlight/backend/internal/mockidp"
)

type ssoEnv struct {
	*testEnv
	idp *mockidp.Server
}

func newSSOEnv(t *testing.T, configure func(*config.Config), users ...mockidp.User) *ssoEnv {
	t.Helper()
	idp := mockidp.New("greenlight-test", "test-client-secret", users...)
	idpServer := httptest.NewServer(idp.Handler())
	t.Cleanup(idpServer.Close)
	idp.Issuer = idpServer.URL
	e := newEnvWith(t, func(c *config.Config) {
		c.OIDC = config.OIDCConfig{Issuer: idp.Issuer, ClientID: "greenlight-test", ClientSecret: "test-client-secret",
			ButtonLabel: "Sign in with Microsoft", DefaultRole: "tester", AutoCreate: true,
			GroupRoles: map[string]string{"qa-leads-group-id": "lead", "Greenlight.Viewer": "viewer"}}
		c.PasswordLogin = "admins"
		if configure != nil {
			configure(c)
		}
	})
	return &ssoEnv{e, idp}
}

// signIn runs the browser flow for email and returns where Greenlight finally sends
// the browser: /login/callback#token=... on success, /login?sso_error=... on failure.
func (e *ssoEnv) signIn(t *testing.T, email, next string, tweak func(callback *url.URL)) *url.URL {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) *url.URL {
		t.Helper()
		resp, err := hc.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("GET %s: status %d, want a redirect", u, resp.StatusCode)
		}
		loc, err := url.Parse(resp.Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	toIdP := get(e.base + "/auth/oidc/login?next=" + url.QueryEscape(next))
	if !strings.HasPrefix(toIdP.String(), e.idp.Issuer+"/authorize") {
		t.Fatalf("login redirected to %s", toIdP)
	}
	q := toIdP.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" ||
		q.Get("redirect_uri") != e.url+"/api/v1/auth/oidc/callback" || !strings.Contains(q.Get("scope"), "openid") {
		t.Fatalf("authorize request: %s", toIdP)
	}
	q.Set("login_hint", email)
	q.Set("auto", "1")
	toIdP.RawQuery = q.Encode()
	callback := get(toIdP.String())
	if tweak != nil {
		tweak(callback)
	}
	return get(callback.String())
}

// token extracts the session token from a successful sign-in redirect.
func (e *ssoEnv) token(t *testing.T, final *url.URL) (*client, string) {
	t.Helper()
	if final.Path != "/login/callback" {
		t.Fatalf("sign-in failed: %s (%s)", final, final.Query().Get("sso_error"))
	}
	frag, _ := url.ParseQuery(final.Fragment)
	return &client{t: t, base: e.base, token: frag.Get("token")}, frag.Get("next")
}

func ssoError(t *testing.T, final *url.URL) string {
	t.Helper()
	if final.Path != "/login" || final.Query().Get("sso_error") == "" {
		t.Fatalf("expected a sign-in error, got %s", final)
	}
	return final.Query().Get("sso_error")
}

func TestSSOSignIn(t *testing.T) {
	ana := mockidp.User{Subject: "sub-ana", Email: "sso-ana@test.local", Name: "Ana Lead", Groups: []string{"qa-leads-group-id", "other-group"}}
	ben := mockidp.User{Subject: "sub-ben", Email: "sso-ben@test.local", Name: "Ben Tester"}
	chen := mockidp.User{Subject: "sub-chen", Email: "sso-chen@test.local", Name: "Chen Viewer", Roles: []string{"Greenlight.Viewer"}}
	noMail := mockidp.User{Subject: "sub-dee", Email: "SSO-Dee@Test.Local", Name: "Dee", NoEmail: true}
	e := newSSOEnv(t, nil, ana, ben, chen, noMail)

	// The sign-in page learns what is available.
	var prov map[string]any
	(&client{t: t, base: e.base}).do("GET", "/auth/providers", nil, 200, &prov)
	if prov["password_login"] != "admins" || prov["sso"].(map[string]any)["label"] != "Sign in with Microsoft" {
		t.Fatalf("providers: %+v", prov)
	}

	// New user, no groups: created with the default role; "next" is kept.
	bc, next := e.token(t, e.signIn(t, ben.Email, "/projects/7/runs", nil))
	var me User
	bc.do("GET", "/auth/me", nil, 200, &me)
	if me.Email != ben.Email || me.Name != "Ben Tester" || me.Role != "tester" || !me.SSOLinked || me.HasPassword || me.LastLoginAt == nil || next != "/projects/7/runs" {
		t.Fatalf("ben: %+v next=%q", me, next)
	}
	// Same identity again: same account.
	bc2, _ := e.token(t, e.signIn(t, ben.Email, "/", nil))
	var me2 User
	bc2.do("GET", "/auth/me", nil, 200, &me2)
	if me2.ID != me.ID {
		t.Fatalf("second sign-in made a new account: %d vs %d", me2.ID, me.ID)
	}

	// Group and app-role mapping.
	ac, _ := e.token(t, e.signIn(t, ana.Email, "/", nil))
	ac.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "lead" {
		t.Fatalf("ana role %q", me.Role)
	}
	ac.do("POST", "/projects", map[string]string{"name": "Made by SSO lead"}, 201, nil)
	cc, _ := e.token(t, e.signIn(t, chen.Email, "/", nil))
	cc.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "viewer" {
		t.Fatalf("chen role %q", me.Role)
	}
	// Leaving the group takes the role away at the next sign-in.
	ana.Groups = nil
	e.idp.SetUsers(ana, ben, chen, noMail)
	ac, _ = e.token(t, e.signIn(t, ana.Email, "/", nil))
	ac.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "tester" {
		t.Fatalf("ana after leaving group: %q", me.Role)
	}

	// No email claim: preferred_username is used, lower-cased.
	dc, _ := e.token(t, e.signIn(t, noMail.Email, "/", nil))
	dc.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Email != "sso-dee@test.local" {
		t.Fatalf("dee email %q", me.Email)
	}

	// An existing password account is linked by email, keeps its id and the role an
	// admin gave it, and (not being an admin) can no longer use its password.
	var existing User
	e.admin.do("POST", "/users", map[string]string{"email": "sso-eve@test.local", "name": "Eve", "role": "lead", "password": "eve-password"}, 201, &existing)
	eve := mockidp.User{Subject: "sub-eve", Email: "sso-eve@test.local", Name: "Eve Example"}
	e.idp.SetUsers(eve)
	ec, _ := e.token(t, e.signIn(t, eve.Email, "/", nil))
	ec.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.ID != existing.ID || !me.SSOLinked || me.Name != "Eve Example" || me.Role != "lead" {
		t.Fatalf("linked eve: %+v (was %+v)", me, existing)
	}
	anon := &client{t: t, base: e.base}
	anon.do("POST", "/auth/login", map[string]string{"email": "sso-eve@test.local", "password": "eve-password"}, 403, nil)
	// Admins keep password sign-in, and group sync never demotes an admin.
	e.login(t, "admin@test.local", "admin-password")
	adminID := mockidp.User{Subject: "sub-admin", Email: "admin@test.local", Name: "Administrator"}
	e.idp.SetUsers(adminID)
	adc, _ := e.token(t, e.signIn(t, adminID.Email, "/", nil))
	adc.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "admin" {
		t.Fatalf("admin was demoted to %q", me.Role)
	}

	// Another identity claiming an already-linked email is refused.
	impostor := mockidp.User{Subject: "sub-impostor", Email: "sso-eve@test.local", Name: "Not Eve"}
	e.idp.SetUsers(impostor)
	if msg := ssoError(t, e.signIn(t, impostor.Email, "/", nil)); !strings.Contains(msg, "already linked") {
		t.Fatalf("impostor: %q", msg)
	}

	// Deactivated accounts cannot sign in.
	e.admin.do("PATCH", fmt.Sprintf("/users/%d", existing.ID), map[string]any{"is_active": false}, 200, nil)
	e.idp.SetUsers(eve)
	if msg := ssoError(t, e.signIn(t, eve.Email, "/", nil)); !strings.Contains(msg, "deactivated") {
		t.Fatalf("deactivated: %q", msg)
	}
}

func TestSSORejectsBadResponses(t *testing.T) {
	u := mockidp.User{Subject: "sub-x", Email: "sso-x@test.local", Name: "X"}
	e := newSSOEnv(t, nil, u)
	cases := map[string]func(map[string]any){
		"wrong nonce":    func(c map[string]any) { c["nonce"] = "attacker" },
		"wrong audience": func(c map[string]any) { c["aud"] = "some-other-app" },
		"wrong issuer":   func(c map[string]any) { c["iss"] = "https://evil.example" },
		"expired":        func(c map[string]any) { c["exp"] = 1000 },
	}
	for name, tamper := range cases {
		e.idp.Tamper = tamper
		if msg := ssoError(t, e.signIn(t, u.Email, "/", nil)); !strings.Contains(msg, "could not be verified") {
			t.Errorf("%s: %q", name, msg)
		}
	}
	// Forged state, replayed code, provider error.
	if msg := ssoError(t, e.signIn(t, u.Email, "/", func(cb *url.URL) {
		q := cb.Query()
		q.Set("state", "forged")
		cb.RawQuery = q.Encode()
	})); !strings.Contains(msg, "did not match") {
		t.Errorf("forged state: %q", msg)
	}
	if msg := ssoError(t, e.signIn(t, u.Email, "/", func(cb *url.URL) {
		q := cb.Query()
		q.Del("code")
		q.Set("error", "access_denied")
		q.Set("error_description", "The user cancelled.")
		cb.RawQuery = q.Encode()
	})); !strings.Contains(msg, "The user cancelled") {
		t.Errorf("provider error: %q", msg)
	}
	// A callback without the browser's state cookie (e.g. a link sent to a victim).
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).
		Get(e.base + "/auth/oidc/callback?code=abc&state=def")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, _ := url.Parse(resp.Header.Get("Location"))
	if !strings.Contains(ssoError(t, loc), "expired") {
		t.Errorf("no cookie: %s", loc)
	}
	// "next" can only point inside Greenlight.
	for _, next := range []string{"//evil.example/x", "https://evil.example", "/\\evil.example"} {
		if _, got := e.token(t, e.signIn(t, u.Email, next, nil)); got != "/" {
			t.Errorf("next %q became %q", next, got)
		}
	}
}

func TestSSOWithoutAutoCreateAndPasswordOff(t *testing.T) {
	u := mockidp.User{Subject: "sub-new", Email: "sso-new@test.local", Name: "New"}
	e := newSSOEnv(t, func(c *config.Config) { c.OIDC.AutoCreate = false }, u)
	if msg := ssoError(t, e.signIn(t, u.Email, "/", nil)); !strings.Contains(msg, "no Greenlight account") {
		t.Fatalf("auto-create off: %q", msg)
	}
	// Once an admin adds them, they can sign in.
	var added User // no password needed when single sign-on is on
	e.admin.do("POST", "/users", map[string]string{"email": u.Email, "name": "New", "role": "viewer"}, 201, &added)
	if added.HasPassword {
		t.Fatal("password-less account reports a password")
	}
	c, _ := e.token(t, e.signIn(t, u.Email, "/", nil))
	var me User
	c.do("GET", "/auth/me", nil, 200, &me)
	if me.Role != "viewer" {
		t.Fatalf("role %q", me.Role) // the admin's choice stands: no group mapping matched
	}
	// A group that maps to a role overrides it; leaving the group goes back to the default.
	u.Roles = []string{"Greenlight.Viewer"}
	e.idp.SetUsers(u)
	ana := mockidp.User{Subject: "sub-ana2", Email: "sso-ana2@test.local", Name: "Ana", Groups: []string{"qa-leads-group-id"}}
	e.admin.do("POST", "/users", map[string]string{"email": ana.Email, "name": "Ana", "role": "viewer", "password": "temporary-pass"}, 201, nil)
	e.idp.SetUsers(ana)
	c, _ = e.token(t, e.signIn(t, ana.Email, "/", nil))
	c.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "lead" {
		t.Fatalf("mapped over manual: %q", me.Role)
	}
	ana.Groups = nil
	e.idp.SetUsers(ana)
	c, _ = e.token(t, e.signIn(t, ana.Email, "/", nil))
	c.do("GET", "/auth/me", nil, 200, fresh(&me))
	if me.Role != "tester" {
		t.Fatalf("after leaving the group: %q", me.Role)
	}

	e.srv.cfg.PasswordLogin = "off"
	(&client{t: t, base: e.base}).do("POST", "/auth/login", map[string]string{"email": "admin@test.local", "password": "admin-password"}, 403, nil)
	// Wrong passwords still get 401, not a hint that the account exists.
	(&client{t: t, base: e.base}).do("POST", "/auth/login", map[string]string{"email": "admin@test.local", "password": "nope"}, 401, nil)
}

func TestSSONotConfigured(t *testing.T) {
	e := newEnv(t)
	anon := &client{t: t, base: e.base}
	var prov map[string]any
	anon.do("GET", "/auth/providers", nil, 200, &prov)
	if prov["sso"] != nil || prov["password_login"] != "all" {
		t.Fatalf("providers: %+v", prov)
	}
	anon.do("GET", "/auth/oidc/login", nil, 404, nil)
}

// TestSSOOnly: with password sign-in off, nobody can use or set a password, and the
// first admin gets in by signing in with the email in GREENLIGHT_ADMIN_EMAIL.
func TestSSOOnly(t *testing.T) {
	first := mockidp.User{Subject: "sub-first-admin", Email: "sso-only-admin@test.local", Name: "Jo Admin"}
	tester := mockidp.User{Subject: "sub-only-t", Email: "sso-only-t@test.local", Name: "Only Tester"}
	e := newSSOEnv(t, nil, first, tester)
	e.srv.cfg.PasswordLogin = "off" // after setup: the shared test admin signed in with a password first
	admin := e.admin
	anon := &client{t: t, base: e.base}

	var prov map[string]any
	anon.do("GET", "/auth/providers", nil, 200, &prov)
	if prov["password_login"] != "off" {
		t.Fatalf("providers: %+v", prov)
	}
	anon.do("POST", "/auth/login", map[string]string{"email": "admin@test.local", "password": "admin-password"}, 403, nil)

	// A password-less admin account (like the first admin on a new install, created
	// from GREENLIGHT_ADMIN_EMAIL) is linked on its first single sign-on and keeps admin.
	admin.do("POST", "/users", map[string]string{"email": first.Email, "name": "Admin", "role": "admin"}, 201, nil)
	ac, _ := e.token(t, e.signIn(t, first.Email, "/", nil))
	var me User
	ac.do("GET", "/auth/me", nil, 200, &me)
	if me.Role != "admin" || !me.SSOLinked {
		t.Fatalf("first admin: %+v", me)
	}

	// Passwords cannot be set or changed.
	admin.do("POST", "/users", map[string]string{"email": "sso-only-x@test.local", "name": "X", "role": "tester", "password": "some-password"}, 400, nil)
	var added User
	admin.do("POST", "/users", map[string]string{"email": "sso-only-x@test.local", "name": "X", "role": "tester"}, 201, &added)
	admin.do("PATCH", fmt.Sprintf("/users/%d", added.ID), map[string]any{"password": "some-password"}, 400, nil)
	admin.do("PATCH", fmt.Sprintf("/users/%d", added.ID), map[string]any{"role": "lead"}, 200, nil) // other edits still work
	admin.do("POST", "/auth/password", map[string]string{"current_password": "admin-password", "new_password": "new-password-1"}, 400, nil)
	var cfg map[string]any
	admin.do("GET", "/config", nil, 200, &cfg)
	if cfg["password_login"] != "off" {
		t.Fatalf("config: %+v", cfg)
	}

	// Single sign-on and API tokens keep working.
	tc, _ := e.token(t, e.signIn(t, tester.Email, "/", nil))
	var tok APIToken
	tc.do("POST", "/tokens", map[string]string{"name": "CI"}, 201, &tok)
	(&client{t: t, base: e.base, token: tok.Token}).do("GET", "/auth/me", nil, 200, nil)
}
