// Package mockidp is a small OpenID Connect provider for tests and local development.
// It issues Entra ID-style tokens (oid, tid, preferred_username, groups, roles) for a
// fixed list of users. It is NOT secure and must never be used in production.
package mockidp

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type User struct {
	Subject string // stable id ("sub" and "oid")
	Email   string // sent as preferred_username, and as email unless NoEmail
	Name    string
	Groups  []string // group object ids
	Roles   []string // app role values
	NoEmail bool     // like Entra accounts without the optional email claim
}

type Server struct {
	Issuer       string // set by the caller to the server's base URL
	ClientID     string
	ClientSecret string
	TenantID     string

	mu    sync.Mutex
	users []User
	codes map[string]grant
	key   *rsa.PrivateKey
	kid   string
	// Tamper lets tests corrupt the next token (e.g. change the nonce or audience).
	Tamper func(claims map[string]any)
}

type grant struct {
	user      User
	nonce     string
	challenge string
	redirect  string
	expires   time.Time
}

func New(clientID, clientSecret string, users ...User) *Server {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return &Server{ClientID: clientID, ClientSecret: clientSecret, TenantID: "00000000-0000-0000-0000-00000000test",
		users: users, codes: map[string]grant{}, key: key, kid: randomID()}
}

// SetUsers replaces the user list (e.g. to change someone's groups between sign-ins).
func (s *Server) SetUsers(users ...User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.users = users
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", s.discovery)
	mux.HandleFunc("/keys", s.jwks)
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	return mux
}

func (s *Server) discovery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                s.Issuer,
		"authorization_endpoint":                s.Issuer + "/authorize",
		"token_endpoint":                        s.Issuer + "/token",
		"jwks_uri":                              s.Issuer + "/keys",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"pairwise"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (s *Server) jwks(w http.ResponseWriter, r *http.Request) {
	pub := s.key.PublicKey
	writeJSON(w, map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": s.kid,
		"n": b64(pub.N.Bytes()), "e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

var pickPage = template.Must(template.New("pick").Parse(`<!doctype html><html><head><title>Mock sign-in</title>
<style>body{font-family:system-ui;max-width:420px;margin:60px auto;padding:0 16px}button{display:block;width:100%;margin:8px 0;padding:10px;font-size:15px;cursor:pointer}
.warn{background:#fff3cd;padding:8px 12px;border-radius:6px;font-size:13px}</style></head><body>
<h2>Mock identity provider</h2><p class="warn">Development only. Choose who to sign in as.</p>
<form method="post">{{range .Hidden}}<input type="hidden" name="{{.K}}" value="{{.V}}">{{end}}
{{range .Users}}<button name="login_hint" value="{{.Email}}">{{.Name}} &lt;{{.Email}}&gt;</button>{{end}}</form></body></html>`))

// authorize shows a user picker, or signs in login_hint directly when auto=1.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	q := r.Form
	if q.Get("client_id") != s.ClientID {
		http.Error(w, "unknown client_id", 400)
		return
	}
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		http.Error(w, "this provider requires response_type=code with an S256 PKCE challenge", 400)
		return
	}
	redirect := q.Get("redirect_uri")
	hint := q.Get("login_hint")
	if hint == "" || (r.Method == http.MethodGet && q.Get("auto") != "1") {
		type kv struct{ K, V string }
		var hidden []kv
		for k, vs := range q {
			if k != "login_hint" {
				hidden = append(hidden, kv{k, vs[0]})
			}
		}
		s.mu.Lock()
		users := append([]User{}, s.users...)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pickPage.Execute(w, map[string]any{"Users": users, "Hidden": hidden})
		return
	}
	s.mu.Lock()
	var user *User
	for i := range s.users {
		if strings.EqualFold(s.users[i].Email, hint) {
			user = &s.users[i]
		}
	}
	if user == nil {
		s.mu.Unlock()
		http.Error(w, "unknown user", 400)
		return
	}
	code := randomID()
	s.codes[code] = grant{user: *user, nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: redirect, expires: time.Now().Add(time.Minute)}
	s.mu.Unlock()
	u, _ := url.Parse(redirect)
	v := u.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	u.RawQuery = v.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.Form.Get("client_id"), r.Form.Get("client_secret")
	}
	if id != s.ClientID || secret != s.ClientSecret {
		tokenError(w, "invalid_client")
		return
	}
	s.mu.Lock()
	g, found := s.codes[r.Form.Get("code")]
	delete(s.codes, r.Form.Get("code")) // codes are single use
	tamper := s.Tamper
	s.Tamper = nil
	s.mu.Unlock()
	if !found || time.Now().After(g.expires) || r.Form.Get("redirect_uri") != g.redirect {
		tokenError(w, "invalid_grant")
		return
	}
	sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
	if b64(sum[:]) != g.challenge {
		tokenError(w, "invalid_grant") // PKCE check failed
		return
	}
	now := time.Now()
	claims := map[string]any{
		"iss": s.Issuer, "aud": s.ClientID, "sub": g.user.Subject, "oid": g.user.Subject, "tid": s.TenantID,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": g.nonce,
		"name": g.user.Name, "preferred_username": g.user.Email,
	}
	if !g.user.NoEmail {
		claims["email"] = g.user.Email
	}
	if len(g.user.Groups) > 0 {
		claims["groups"] = g.user.Groups
	}
	if len(g.user.Roles) > 0 {
		claims["roles"] = g.user.Roles
	}
	if tamper != nil {
		tamper(claims)
	}
	writeJSON(w, map[string]any{"access_token": randomID(), "token_type": "Bearer", "expires_in": 3600, "id_token": s.sign(claims)})
}

func (s *Server) sign(claims map[string]any) string {
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": s.kid})
	body, _ := json.Marshal(claims)
	unsigned := b64(header) + "." + b64(body)
	h := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, h[:])
	if err != nil {
		panic(err)
	}
	return unsigned + "." + b64(sig)
}

func tokenError(w http.ResponseWriter, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	fmt.Fprintf(w, `{"error":%q}`, code)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
