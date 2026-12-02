package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
)

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	ip := clientIP(r)
	if wait := s.limiter.blocked(email, ip); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return httpError{429, fmt.Sprintf("too many failed sign-in attempts; try again in %d minute(s)", int(wait.Minutes())+1)}
	}
	var id int64
	var hash, role string
	var active bool
	err := s.db.QueryRow(r.Context(), `SELECT id, password_hash, is_active, role FROM users WHERE email = ?`, email).Scan(&id, &hash, &active, &role)
	if err != nil {
		hash = auth.DummyHash() // same work as a real check
	}
	if pwOK := auth.CheckPassword(hash, in.Password); err != nil || !active || !pwOK {
		s.limiter.fail(email, ip)
		return httpError{401, "incorrect email or password"}
	}
	s.limiter.succeed(email)
	if err := s.passwordAllowed(role); err != nil {
		return err
	}
	_, _ = s.db.Exec(r.Context(), `UPDATE users SET last_login_at = ? WHERE id = ?`, now(), id)
	token, exp, err := auth.IssueSession([]byte(s.cfg.JWTSecret), id)
	if err != nil {
		return err
	}
	u, err := s.loadUser(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"token": token, "expires_at": exp, "user": u})
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, currentUser(r))
	return nil
}

func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, map[string]any{
		"version":           Version,
		"db_driver":         s.cfg.DBDriver,
		"jira_base_url":     s.cfg.Jira.BaseURL,
		"jira_push_enabled": s.cfg.Jira.PushEnabled(),
		"max_upload_mb":     s.cfg.MaxUploadMB,
		"sso_enabled":       s.cfg.OIDC.Enabled(),
		"password_login":    s.cfg.PasswordLogin,
	})
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if s.cfg.SSOOnly() {
		return errPasswordsOff
	}
	u := currentUser(r)
	var hash string
	if err := s.db.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id = ?`, u.ID).Scan(&hash); err != nil {
		return err
	}
	if !auth.CheckPassword(hash, in.Current) {
		return badRequest("current password is incorrect")
	}
	newHash, err := auth.HashPassword(in.New)
	if err != nil {
		return badRequest(err.Error())
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET password_hash = ? WHERE id = ?`, newHash, u.ID); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.db.Query(r.Context(), `SELECT `+userCols+` FROM users u ORDER BY u.name`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return err
		}
		out = append(out, u)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string `json:"email"`
		Name     string `json:"name"`
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	email, err := trimRequired("email", strings.ToLower(in.Email), 255)
	if err != nil {
		return err
	}
	if !strings.Contains(email, "@") {
		return badRequest("email is not valid")
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	if !auth.ValidRole(in.Role) {
		return badRequest("role must be viewer, tester, lead or admin")
	}
	// With single sign-on, accounts can be added without a password: the person signs
	// in with their organisation account and is linked by email.
	if in.Password != "" && s.cfg.SSOOnly() {
		return errPasswordsOff
	}
	hash := ""
	if in.Password != "" || !s.cfg.OIDC.Enabled() {
		if hash, err = auth.HashPassword(in.Password); err != nil {
			return badRequest(err.Error())
		}
	}
	id, err := s.db.InsertID(r.Context(), "users", []string{"email", "name", "password_hash", "role", "is_active", "created_at"},
		email, name, hash, in.Role, true, now())
	if err != nil {
		return err
	}
	u, err := s.loadUser(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, 201, u)
	return nil
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Name     *string `json:"name"`
		Role     *string `json:"role"`
		IsActive *bool   `json:"is_active"`
		Password *string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	u, err := s.loadUser(r.Context(), id)
	if err != nil {
		return err
	}
	me := currentUser(r)
	if in.Name != nil {
		if u.Name, err = trimRequired("name", *in.Name, 255); err != nil {
			return err
		}
	}
	if in.Role != nil {
		if !auth.ValidRole(*in.Role) {
			return badRequest("role must be viewer, tester, lead or admin")
		}
		if id == me.ID && *in.Role != auth.RoleAdmin {
			return badRequest("you cannot remove your own admin role")
		}
		u.Role = *in.Role
	}
	if in.IsActive != nil {
		if id == me.ID && !*in.IsActive {
			return badRequest("you cannot deactivate your own account")
		}
		u.IsActive = *in.IsActive
	}
	if in.Role != nil { // an admin's choice is not overridden by group sync
		if _, err := s.db.Exec(r.Context(), `UPDATE users SET role_source = ? WHERE id = ?`, "manual", id); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET name = ?, role = ?, is_active = ? WHERE id = ?`,
		u.Name, u.Role, u.IsActive, id); err != nil {
		return err
	}
	if in.Password != nil && *in.Password != "" && s.cfg.SSOOnly() {
		return errPasswordsOff
	}
	if in.Password != nil && *in.Password != "" {
		hash, err := auth.HashPassword(*in.Password)
		if err != nil {
			return badRequest(err.Error())
		}
		if _, err := s.db.Exec(r.Context(), `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
			return err
		}
	}
	writeJSON(w, 200, u)
	return nil
}

// ---- API tokens (for CI / automation) ----

type APIToken struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	Token      string     `json:"token,omitempty"` // only returned on creation
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.db.Query(r.Context(),
		`SELECT id, name, token_prefix, created_at, last_used_at FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC`,
		currentUser(r).ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.CreatedAt, &t.LastUsedAt); err != nil {
			return err
		}
		out = append(out, t)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := trimRequired("name", in.Name, 255)
	if err != nil {
		return err
	}
	plain, hash, prefix, err := auth.NewAPIToken()
	if err != nil {
		return err
	}
	t := APIToken{Name: name, Prefix: prefix, CreatedAt: now(), Token: plain}
	t.ID, err = s.db.InsertID(r.Context(), "api_tokens", []string{"user_id", "name", "token_hash", "token_prefix", "created_at"},
		currentUser(r).ID, name, hash, prefix, t.CreatedAt)
	if err != nil {
		return err
	}
	writeJSON(w, 201, t)
	return nil
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(r.Context(), `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, currentUser(r).ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpError{404, "not found"}
	}
	w.WriteHeader(204)
	return nil
}

// errPasswordsOff is returned when someone tries to set a password while people can
// only sign in with single sign-on.
var errPasswordsOff = httpError{400, "Password sign-in is turned off: people sign in with single sign-on only, so passwords can't be set."}
