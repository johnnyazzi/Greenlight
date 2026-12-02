// Package api implements Greenlight's REST API.
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
	"github.com/johnnyazzi/greenlight/backend/internal/config"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

const Version = "1.0.0"

type Server struct {
	cfg     config.Config
	db      *db.DB
	http    *http.Client
	limiter *loginLimiter
	sso     ssoProvider
}

func New(cfg config.Config, database *db.DB) *Server {
	return &Server{cfg: cfg, db: database, http: &http.Client{Timeout: 20 * time.Second}, limiter: newLoginLimiter()}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	if s.cfg.TrustProxy {
		r.Use(middleware.RealIP)
	}
	r.Use(middleware.RequestID, middleware.Logger, middleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, 200, map[string]string{"status": "ok"})
		})
		r.Post("/auth/login", s.wrap(s.login))
		r.Get("/auth/providers", s.providers)
		r.Get("/auth/oidc/login", s.oidcLogin)
		r.Get("/auth/oidc/callback", s.oidcCallback)

		r.Group(func(r chi.Router) {
			r.Use(s.authenticate)

			r.Get("/config", s.wrap(s.getConfig))
			r.Get("/auth/me", s.wrap(s.me))
			r.Post("/auth/password", s.wrap(s.changePassword))

			r.Get("/users", s.wrap(s.listUsers))
			r.With(s.require(auth.RoleAdmin)).Post("/users", s.wrap(s.createUser))
			r.With(s.require(auth.RoleAdmin)).Patch("/users/{id}", s.wrap(s.updateUser))

			r.Get("/tokens", s.wrap(s.listTokens))
			r.Post("/tokens", s.wrap(s.createToken))
			r.Delete("/tokens/{id}", s.wrap(s.deleteToken))

			r.Get("/projects", s.wrap(s.listProjects))
			r.With(s.require(auth.RoleLead)).Post("/projects", s.wrap(s.createProject))
			r.Get("/projects/{id}", s.wrap(s.getProject))
			r.With(s.require(auth.RoleLead)).Patch("/projects/{id}", s.wrap(s.updateProject))
			r.With(s.require(auth.RoleLead)).Delete("/projects/{id}", s.wrap(s.deleteProject))
			r.Get("/projects/{id}/dashboard", s.wrap(s.projectDashboard))
			r.Get("/projects/{id}/activity", s.wrap(s.projectActivity))
			r.Get("/projects/{id}/members", s.wrap(s.listMembers))
			r.With(s.require(auth.RoleLead)).Put("/projects/{id}/members", s.wrap(s.setMembers))

			r.Get("/projects/{id}/sections", s.wrap(s.listSections))
			r.With(s.require(auth.RoleTester)).Post("/projects/{id}/sections", s.wrap(s.createSection))
			r.With(s.require(auth.RoleTester)).Patch("/sections/{id}", s.wrap(s.updateSection))
			r.With(s.require(auth.RoleLead)).Delete("/sections/{id}", s.wrap(s.deleteSection))

			r.Get("/projects/{id}/cases", s.wrap(s.listCases))
			r.With(s.require(auth.RoleTester)).Post("/projects/{id}/cases", s.wrap(s.createCase))
			r.With(s.require(auth.RoleTester)).Post("/projects/{id}/cases/import", s.wrap(s.importCases))
			r.Get("/projects/{id}/cases/export.csv", s.wrap(s.exportCases))
			r.Get("/cases/{id}", s.wrap(s.getCase))
			r.With(s.require(auth.RoleTester)).Patch("/cases/{id}", s.wrap(s.updateCase))
			r.With(s.require(auth.RoleTester)).Delete("/cases/{id}", s.wrap(s.deleteCase))
			r.Get("/cases/{id}/history", s.wrap(s.caseHistory))
			r.Get("/cases/{id}/results", s.wrap(s.caseResults))

			r.Get("/projects/{id}/fields", s.wrap(s.listFields))
			r.With(s.require(auth.RoleLead)).Post("/projects/{id}/fields", s.wrap(s.createField))
			r.With(s.require(auth.RoleLead)).Patch("/fields/{id}", s.wrap(s.updateField))
			r.With(s.require(auth.RoleLead)).Delete("/fields/{id}", s.wrap(s.deleteField))

			r.Get("/projects/{id}/shared-steps", s.wrap(s.listShared))
			r.With(s.require(auth.RoleTester)).Post("/projects/{id}/shared-steps", s.wrap(s.createShared))
			r.Get("/shared-steps/{id}", s.wrap(s.getShared))
			r.With(s.require(auth.RoleTester)).Patch("/shared-steps/{id}", s.wrap(s.updateShared))
			r.With(s.require(auth.RoleLead)).Delete("/shared-steps/{id}", s.wrap(s.deleteShared))

			r.Get("/projects/{id}/milestones", s.wrap(s.listMilestones))
			r.With(s.require(auth.RoleLead)).Post("/projects/{id}/milestones", s.wrap(s.createMilestone))
			r.Get("/milestones/{id}", s.wrap(s.getMilestone))
			r.With(s.require(auth.RoleLead)).Patch("/milestones/{id}", s.wrap(s.updateMilestone))
			r.With(s.require(auth.RoleLead)).Delete("/milestones/{id}", s.wrap(s.deleteMilestone))

			r.Get("/projects/{id}/plans", s.wrap(s.listPlans))
			r.With(s.require(auth.RoleLead)).Post("/projects/{id}/plans", s.wrap(s.createPlan))
			r.Get("/plans/{id}", s.wrap(s.getPlan))
			r.With(s.require(auth.RoleLead)).Patch("/plans/{id}", s.wrap(s.updatePlan))
			r.With(s.require(auth.RoleLead)).Delete("/plans/{id}", s.wrap(s.deletePlan))

			r.Get("/projects/{id}/runs", s.wrap(s.listRuns))
			r.With(s.require(auth.RoleTester)).Post("/projects/{id}/runs", s.wrap(s.createRun))
			r.Get("/runs/{id}", s.wrap(s.getRun))
			r.With(s.require(auth.RoleTester)).Patch("/runs/{id}", s.wrap(s.updateRun))
			r.With(s.require(auth.RoleLead)).Delete("/runs/{id}", s.wrap(s.deleteRun))
			r.With(s.require(auth.RoleTester)).Post("/runs/{id}/close", s.wrap(s.closeRun))
			r.With(s.require(auth.RoleTester)).Put("/runs/{id}/cases", s.wrap(s.setRunCases))
			r.Get("/runs/{id}/tests", s.wrap(s.listTests))
			r.With(s.require(auth.RoleTester)).Post("/runs/{id}/results", s.wrap(s.addResultsByCase))
			r.Get("/runs/{id}/export.csv", s.wrap(s.exportRunCSV))

			r.Get("/tests/{id}", s.wrap(s.getTest))
			r.With(s.require(auth.RoleTester)).Patch("/tests/{id}", s.wrap(s.updateTest))
			r.Get("/tests/{id}/results", s.wrap(s.listResults))
			r.With(s.require(auth.RoleTester)).Post("/tests/{id}/results", s.wrap(s.addResult))
			r.With(s.require(auth.RoleTester)).Post("/tests/{id}/jira-issue", s.wrap(s.createJiraIssue))

			r.Get("/attachments", s.wrap(s.listAttachments))
			r.With(s.require(auth.RoleTester)).Post("/attachments", s.wrap(s.uploadAttachment))
			r.Get("/attachments/{id}/download", s.wrap(s.downloadAttachment))
			r.With(s.require(auth.RoleTester)).Delete("/attachments/{id}", s.wrap(s.deleteAttachment))
		})
	})

	if s.cfg.StaticDir != "" {
		r.NotFound(spaHandler(s.cfg.StaticDir))
	}
	return r
}

// spaHandler serves the built React app, falling back to index.html for client routes.
func spaHandler(dir string) http.HandlerFunc {
	fsrv := http.FileServer(http.Dir(dir))
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeErr(w, 404, "not found")
			return
		}
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			http.ServeFile(w, r, filepath.Join(dir, "index.html"))
			return
		}
		fsrv.ServeHTTP(w, r)
	}
}

// ---- auth middleware ----

type ctxKey int

const userKey ctxKey = 1

type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	CreatedAt time.Time `json:"created_at"`
	// SSOLinked is true once the account has signed in with single sign-on.
	SSOLinked   bool       `json:"sso_linked"`
	HasPassword bool       `json:"has_password"`
	LastLoginAt *time.Time `json:"last_login_at"`
}

// userCols and scanUser read a user from "users u".
const userCols = `u.id, u.email, u.name, u.role, u.is_active, u.created_at, u.external_subject, u.last_login_at,
	CASE WHEN u.password_hash = '' THEN 0 ELSE 1 END`

func scanUser(sc interface{ Scan(...any) error }) (User, error) {
	var u User
	var ext *string
	var hasPw int
	err := sc.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt, &ext, &u.LastLoginAt, &hasPw)
	u.SSOLinked, u.HasPassword = ext != nil, hasPw == 1
	return u, err
}

func currentUser(r *http.Request) *User { return r.Context().Value(userKey).(*User) }

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
		}
		if token == "" {
			writeErr(w, 401, "authentication required")
			return
		}
		var userID int64
		if strings.HasPrefix(token, auth.APITokenPrefix) {
			hash := auth.HashAPIToken(token)
			var tokID int64
			err := s.db.QueryRow(r.Context(), `SELECT id, user_id FROM api_tokens WHERE token_hash = ?`, hash).Scan(&tokID, &userID)
			if err != nil {
				writeErr(w, 401, "invalid API token")
				return
			}
			_, _ = s.db.Exec(r.Context(), `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, now(), tokID)
		} else {
			id, err := auth.ParseSession([]byte(s.cfg.JWTSecret), token)
			if err != nil {
				writeErr(w, 401, "session expired, please sign in again")
				return
			}
			userID = id
		}
		u, err := s.loadUser(r.Context(), userID)
		if err != nil || !u.IsActive {
			writeErr(w, 401, "account is disabled or missing")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func (s *Server) require(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !auth.HasRole(currentUser(r).Role, role) {
				writeErr(w, 403, "this action requires the "+role+" role or higher")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) loadUser(ctx context.Context, id int64) (*User, error) {
	u, err := scanUser(s.db.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.id = ?`, id))
	return &u, err
}

// EnsureAdmin creates the first admin account when there are no users yet.
func (s *Server) EnsureAdmin(ctx context.Context) error {
	var n int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	hash := ""
	if s.cfg.SSOOnly() {
		// No password: the first sign-in with this email links the account.
		log.Printf("Created the first administrator %s; they sign in with single sign-on.", s.cfg.AdminEmail)
	} else {
		pw := s.cfg.AdminPassword
		if pw == "" {
			pw = "greenlight-admin"
			log.Printf("WARNING: GREENLIGHT_ADMIN_PASSWORD not set; created %s with password %q. Change it after signing in.", s.cfg.AdminEmail, pw)
		}
		var err error
		if hash, err = auth.HashPassword(pw); err != nil {
			return err
		}
	}
	_, err := s.db.InsertID(ctx, "users", []string{"email", "name", "password_hash", "role", "is_active", "created_at"},
		strings.ToLower(s.cfg.AdminEmail), "Administrator", hash, auth.RoleAdmin, true, now())
	return err
}

// ---- helpers ----

func now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// fail maps common errors to HTTP responses.
func fail(w http.ResponseWriter, err error) {
	var he httpError
	switch {
	case errors.As(err, &he):
		writeErr(w, he.status, he.msg)
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, db.ErrNotFound):
		writeErr(w, 404, "not found")
	case db.IsUniqueViolation(err):
		writeErr(w, 409, "that already exists")
	default:
		log.Printf("internal error: %v", err)
		writeErr(w, 500, "internal server error")
	}
}

type httpError struct {
	status int
	msg    string
}

func (e httpError) Error() string { return e.msg }

func badRequest(msg string) error { return httpError{400, msg} }

func asHTTPError(err error, target *httpError) bool { return errors.As(err, target) }

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 5<<20))
	if err := dec.Decode(v); err != nil {
		return badRequest("invalid JSON body: " + err.Error())
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("invalid id")
	}
	return id, nil
}

func queryInt(r *http.Request, key string) *int64 {
	v := r.URL.Query().Get(key)
	if v == "" {
		return nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

func trimRequired(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", badRequest(field + " is required")
	}
	if len(v) > max {
		return "", badRequest(field + " is too long")
	}
	return v, nil
}

func clip(v string, max int) string {
	v = strings.TrimSpace(v)
	if len(v) > max {
		return v[:max]
	}
	return v
}

// handler adapts a func returning an error so handlers can `return err`.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (s *Server) wrap(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			fail(w, err)
		}
	}
}
