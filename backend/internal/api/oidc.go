package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// Single sign-on with OpenID Connect (Microsoft Entra ID, or any OIDC provider).
//
//	GET /api/v1/auth/oidc/login?next=/projects/1   -> redirect to the provider
//	GET /api/v1/auth/oidc/callback                 -> back from the provider
//
// The browser's state, nonce and PKCE verifier travel in a short-lived signed cookie.
// After the ID token is verified (signature, issuer, audience, expiry, nonce), the
// user is found by their linked identity, linked by email, or created, and the
// browser is sent to /login/callback#token=... with a normal Greenlight session.

const oidcCookie = "greenlight_oidc"

var errNoRows = sql.ErrNoRows

type ssoProvider struct {
	mu       sync.Mutex
	provider *oidc.Provider
}

// oidcProvider fetches the provider's discovery document once, retrying on later
// requests if it failed, so Greenlight starts even when the provider is unreachable.
func (s *Server) oidcProvider() (*oidc.Provider, error) {
	s.sso.mu.Lock()
	defer s.sso.mu.Unlock()
	if s.sso.provider != nil {
		return s.sso.provider, nil
	}
	// go-oidc keeps this context for fetching signing keys later, so it must not be
	// cancelled; s.http's timeout bounds each request instead.
	p, err := oidc.NewProvider(oidc.ClientContext(context.Background(), s.http), s.cfg.OIDC.Issuer)
	if err != nil {
		return nil, err
	}
	s.sso.provider = p
	return p, nil
}

func (s *Server) oauthConfig(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     s.cfg.OIDC.ClientID,
		ClientSecret: s.cfg.OIDC.ClientSecret,
		Endpoint:     p.Endpoint(),
		RedirectURL:  s.cfg.PublicURL + "/api/v1/auth/oidc/callback",
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
}

// providers tells the sign-in page which methods are available. No auth needed.
func (s *Server) providers(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"password_login": s.cfg.PasswordLogin, "sso": nil}
	if s.cfg.OIDC.Enabled() {
		out["sso"] = map[string]string{"label": s.cfg.OIDC.ButtonLabel, "login_url": "/api/v1/auth/oidc/login"}
	}
	writeJSON(w, 200, out)
}

type oidcState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Next     string `json:"x"`
	Expires  int64  `json:"e"`
}

func (s *Server) cookieKey() []byte {
	k := sha256.Sum256([]byte("greenlight-oidc-cookie:" + s.cfg.JWTSecret))
	return k[:]
}

func (s *Server) sealState(st oidcState) string {
	body, _ := json.Marshal(st)
	enc := base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, s.cookieKey())
	mac.Write([]byte(enc))
	return enc + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *Server) openState(v string) (oidcState, error) {
	var st oidcState
	enc, sig, ok := strings.Cut(v, ".")
	if !ok {
		return st, errors.New("malformed")
	}
	mac := hmac.New(sha256.New, s.cookieKey())
	mac.Write([]byte(enc))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return st, errors.New("bad signature")
	}
	body, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil || json.Unmarshal(body, &st) != nil {
		return st, errors.New("malformed")
	}
	if time.Now().Unix() > st.Expires {
		return st, errors.New("expired")
	}
	return st, nil
}

func randomToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// safeNext only allows paths on this site, so the login cannot redirect elsewhere.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") || strings.ContainsAny(next, "\r\n") {
		return "/"
	}
	return next
}

func (s *Server) setStateCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: oidcCookie, Value: value, Path: "/api/v1/auth/oidc", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(s.cfg.PublicURL, "https://"), SameSite: http.SameSiteLaxMode,
	})
}

// ssoFail sends the browser back to the sign-in page with a message.
func (s *Server) ssoFail(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, s.cfg.PublicURL+"/login?sso_error="+url.QueryEscape(msg), http.StatusFound)
}

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.OIDC.Enabled() {
		writeErr(w, 404, "single sign-on is not configured")
		return
	}
	p, err := s.oidcProvider()
	if err != nil {
		log.Printf("sso: cannot reach identity provider %s: %v", s.cfg.OIDC.Issuer, err)
		s.ssoFail(w, r, "Single sign-on is unavailable right now (the identity provider could not be reached).")
		return
	}
	st := oidcState{State: randomToken(), Nonce: randomToken(), Verifier: oauth2.GenerateVerifier(),
		Next: safeNext(r.URL.Query().Get("next")), Expires: time.Now().Add(10 * time.Minute).Unix()}
	s.setStateCookie(w, s.sealState(st), 600)
	opts := []oauth2.AuthCodeOption{oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier)}
	if hint := r.URL.Query().Get("login_hint"); hint != "" {
		opts = append(opts, oauth2.SetAuthURLParam("login_hint", hint))
	}
	http.Redirect(w, r, s.oauthConfig(p).AuthCodeURL(st.State, opts...), http.StatusFound)
}

type idClaims struct {
	Email             string          `json:"email"`
	PreferredUsername string          `json:"preferred_username"`
	UPN               string          `json:"upn"`
	Name              string          `json:"name"`
	Groups            []string        `json:"groups"`
	Roles             []string        `json:"roles"`
	ClaimNames        json.RawMessage `json:"_claim_names"`
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.OIDC.Enabled() {
		writeErr(w, 404, "single sign-on is not configured")
		return
	}
	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		s.ssoFail(w, r, "Sign-in was not completed: "+clip(msg, 200))
		return
	}
	c, err := r.Cookie(oidcCookie)
	if err != nil {
		s.ssoFail(w, r, "Your sign-in attempt expired or was started in another browser. Please try again.")
		return
	}
	s.setStateCookie(w, "", -1)
	st, err := s.openState(c.Value)
	if err != nil || q.Get("state") == "" || !hmac.Equal([]byte(q.Get("state")), []byte(st.State)) {
		s.ssoFail(w, r, "Your sign-in attempt expired or did not match. Please try again.")
		return
	}
	p, err := s.oidcProvider()
	if err != nil {
		s.ssoFail(w, r, "Single sign-on is unavailable right now (the identity provider could not be reached).")
		return
	}
	ctx := oidc.ClientContext(r.Context(), s.http)
	tok, err := s.oauthConfig(p).Exchange(ctx, q.Get("code"), oauth2.VerifierOption(st.Verifier))
	if err != nil {
		log.Printf("sso: code exchange failed: %v", err)
		s.ssoFail(w, r, "Sign-in failed while talking to the identity provider. Please try again.")
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := p.Verifier(&oidc.Config{ClientID: s.cfg.OIDC.ClientID}).Verify(ctx, raw)
	if err != nil {
		log.Printf("sso: ID token rejected: %v", err)
		s.ssoFail(w, r, "The identity provider's response could not be verified.")
		return
	}
	if !hmac.Equal([]byte(idt.Nonce), []byte(st.Nonce)) {
		log.Printf("sso: nonce mismatch")
		s.ssoFail(w, r, "The identity provider's response could not be verified.")
		return
	}
	var cl idClaims
	if err := idt.Claims(&cl); err != nil {
		s.ssoFail(w, r, "The identity provider's response could not be read.")
		return
	}
	if len(cl.ClaimNames) > 0 && strings.Contains(string(cl.ClaimNames), "groups") {
		log.Printf("sso: %s is in too many groups for the token (Entra groups overage); use app roles for role mapping", idt.Subject)
	}
	email := strings.ToLower(strings.TrimSpace(firstNonEmpty(cl.Email, cl.PreferredUsername, cl.UPN)))
	if !strings.Contains(email, "@") {
		s.ssoFail(w, r, "Your account has no email address that Greenlight can use.")
		return
	}
	u, err := s.ssoUser(r.Context(), idt.Issuer+"|"+idt.Subject, email, strings.TrimSpace(cl.Name), append(cl.Groups, cl.Roles...))
	if err != nil {
		var he httpError
		if errors.As(err, &he) {
			s.ssoFail(w, r, he.msg)
			return
		}
		log.Printf("sso: %v", err)
		s.ssoFail(w, r, "Sign-in failed because of a server error.")
		return
	}
	session, _, err := auth.IssueSession([]byte(s.cfg.JWTSecret), u.ID)
	if err != nil {
		s.ssoFail(w, r, "Sign-in failed because of a server error.")
		return
	}
	// The token goes in the fragment, which browsers never send to servers or log.
	http.Redirect(w, r, s.cfg.PublicURL+"/login/callback#token="+url.QueryEscape(session)+"&next="+url.QueryEscape(st.Next), http.StatusFound)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

var roleRank = map[string]int{auth.RoleViewer: 0, auth.RoleTester: 1, auth.RoleLead: 2, auth.RoleAdmin: 3}

// mappedRole returns the highest role any of the user's groups or app roles maps to,
// or "" if none match.
func (s *Server) mappedRole(groups []string) string {
	best := ""
	for _, g := range groups {
		if r, ok := s.cfg.OIDC.GroupRoles[g]; ok && (best == "" || roleRank[r] > roleRank[best]) {
			best = r
		}
	}
	return best
}

// ssoUser finds, links or creates the account for a signed-in identity and applies
// group-based roles.
func (s *Server) ssoUser(ctx context.Context, subject, email, name string, groups []string) (*User, error) {
	if len(subject) > 400 {
		return nil, httpError{400, "Your account identifier is too long."}
	}
	var id int64
	err := s.db.Tx(ctx, func(c db.Conn) error {
		var role, source string
		var active bool
		var linked *string
		const sel = `SELECT id, role, role_source, is_active, external_subject FROM users WHERE `
		err := c.QueryRow(ctx, sel+`external_subject = ?`, subject).Scan(&id, &role, &source, &active, &linked)
		if errors.Is(err, errNoRows) {
			// Not linked yet: link an existing account with the same email, or create one.
			err = c.QueryRow(ctx, sel+`email = ?`, email).Scan(&id, &role, &source, &active, &linked)
			switch {
			case err == nil && linked != nil:
				return httpError{403, "The Greenlight account for " + email + " is already linked to a different sign-in. Ask an admin for help."}
			case err == nil:
				if _, err := c.Exec(ctx, `UPDATE users SET external_subject = ? WHERE id = ?`, subject, id); err != nil {
					return err
				}
				log.Printf("sso: linked existing account %s to %s", email, subject)
			case errors.Is(err, errNoRows):
				if !s.cfg.OIDC.AutoCreate {
					return httpError{403, "There is no Greenlight account for " + email + ". Ask an admin to add you."}
				}
				role, source = s.cfg.OIDC.DefaultRole, "default"
				if m := s.mappedRole(groups); m != "" {
					role, source = m, "sso"
				}
				if name == "" {
					name = email
				}
				id, err = c.InsertID(ctx, "users", []string{"email", "name", "password_hash", "role", "role_source", "is_active", "created_at", "external_subject"},
					email, clip(name, 255), "", role, source, true, now(), subject)
				if err != nil {
					return err
				}
				active = true
				log.Printf("sso: created account %s (%s)", email, role)
			default:
				return err
			}
		} else if err != nil {
			return err
		}
		if !active {
			return httpError{403, "Your Greenlight account has been deactivated. Ask an admin for help."}
		}
		// Group mappings: a matching group sets the role. Leaving the group removes a
		// role that a group granted (back to the default role), but roles set by an
		// admin are left alone, and an admin is never demoted unless a mapping grants admin.
		if len(s.cfg.OIDC.GroupRoles) > 0 {
			want, wantSource := role, source
			if m := s.mappedRole(groups); m != "" {
				want, wantSource = m, "sso"
			} else if source == "sso" {
				want, wantSource = s.cfg.OIDC.DefaultRole, "default"
			}
			if role == auth.RoleAdmin && want != auth.RoleAdmin && !s.mapsAdmin() {
				want, wantSource = role, source
			}
			if want != role || wantSource != source {
				if _, err := c.Exec(ctx, `UPDATE users SET role = ?, role_source = ? WHERE id = ?`, want, wantSource, id); err != nil {
					return err
				}
				if want != role {
					log.Printf("sso: role of %s changed %s -> %s from group membership", email, role, want)
				}
			}
		}
		if name != "" {
			if _, err := c.Exec(ctx, `UPDATE users SET name = ? WHERE id = ?`, clip(name, 255), id); err != nil {
				return err
			}
		}
		_, err = c.Exec(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, now(), id)
		return err
	})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return nil, httpError{409, "Another account is already using " + email + "."}
		}
		return nil, err
	}
	return s.loadUser(ctx, id)
}

func (s *Server) mapsAdmin() bool {
	for _, r := range s.cfg.OIDC.GroupRoles {
		if r == auth.RoleAdmin {
			return true
		}
	}
	return false
}

// passwordAllowed applies GREENLIGHT_PASSWORD_LOGIN after a correct password.
func (s *Server) passwordAllowed(role string) error {
	switch s.cfg.PasswordLogin {
	case "off":
		return httpError{403, fmt.Sprintf("Password sign-in is turned off. Use \"%s\".", s.cfg.OIDC.ButtonLabel)}
	case "admins":
		if role != auth.RoleAdmin {
			return httpError{403, fmt.Sprintf("Password sign-in is only for administrators. Use \"%s\".", s.cfg.OIDC.ButtonLabel)}
		}
	}
	return nil
}
