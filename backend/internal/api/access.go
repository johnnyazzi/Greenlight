package api

import (
	"context"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// ---- per-project access ----
//
// Admins see every project. Everyone else sees only projects they are a member of.
// The check runs inside the entity loaders (loadProject, loadCase, loadRun, ...), which
// read the signed-in user from the request context, so any handler that loads an entity
// is covered. Requests for projects you cannot see get 404, not 403, so project ids
// are not leaked.

var errNoAccess = httpError{404, "not found"}

func userFrom(ctx context.Context) *User {
	u, _ := ctx.Value(userKey).(*User)
	return u
}

// checkAccess returns errNoAccess unless the context's user may see the project.
// With no user in the context (internal calls) it allows access.
func (s *Server) checkAccess(ctx context.Context, projectID int64) error {
	u := userFrom(ctx)
	if u == nil || u.Role == auth.RoleAdmin {
		return nil
	}
	ok, err := s.isMember(ctx, s.db.Conn, projectID, u.ID)
	if err != nil {
		return err
	}
	if !ok {
		return errNoAccess
	}
	return nil
}

func (s *Server) isMember(ctx context.Context, c db.Conn, projectID, userID int64) (bool, error) {
	var n int
	err := c.QueryRow(ctx, `SELECT COUNT(*) FROM project_members WHERE project_id = ? AND user_id = ?`, projectID, userID).Scan(&n)
	return n > 0, err
}

// checkAssignable makes sure a user can be assigned work in a project.
func (s *Server) checkAssignable(ctx context.Context, projectID, userID int64) error {
	u, err := s.loadUser(ctx, userID)
	if err != nil || !u.IsActive {
		return badRequest("assigned user not found")
	}
	if u.Role == auth.RoleAdmin {
		return nil
	}
	ok, err := s.isMember(ctx, s.db.Conn, projectID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return badRequest(u.Name + " is not a member of this project")
	}
	return nil
}

func addMember(ctx context.Context, c db.Conn, projectID, userID int64) error {
	_, err := c.Exec(ctx, `INSERT INTO project_members (project_id, user_id, added_at) VALUES (?, ?, ?)`, projectID, userID, now())
	return err
}

// listMembers returns the project's members. Admins are included only if they were added.
func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	if _, err := s.loadProject(r.Context(), pid); err != nil {
		return err
	}
	out, err := s.members(r.Context(), pid)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) members(ctx context.Context, pid int64) ([]User, error) {
	rows, err := s.db.Query(ctx, `SELECT u.id, u.email, u.name, u.role, u.is_active, u.created_at
		FROM users u JOIN project_members m ON m.user_id = u.id WHERE m.project_id = ? ORDER BY u.name`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// setMembers replaces the member list. Leads must stay members themselves.
func (s *Server) setMembers(w http.ResponseWriter, r *http.Request) error {
	pid, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := s.loadProject(r.Context(), pid)
	if err != nil {
		return err
	}
	var in struct {
		UserIDs []int64 `json:"user_ids"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	me := currentUser(r)
	want := map[int64]bool{}
	for _, id := range in.UserIDs {
		want[id] = true
	}
	if me.Role != auth.RoleAdmin && !want[me.ID] {
		return badRequest("you cannot remove yourself from the project")
	}
	ids := dedupe(in.UserIDs)
	if len(ids) > 0 {
		inSQL, args := db.In(ids)
		var n int
		if err := s.db.QueryRow(r.Context(), `SELECT COUNT(*) FROM users WHERE id IN `+inSQL, args...).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return badRequest("some users were not found")
		}
	}
	err = s.db.Tx(r.Context(), func(c db.Conn) error {
		if _, err := c.Exec(r.Context(), `DELETE FROM project_members WHERE project_id = ?`, pid); err != nil {
			return err
		}
		for _, id := range ids {
			if err := addMember(r.Context(), c, pid, id); err != nil {
				return err
			}
		}
		return audit(r.Context(), c, pid, "project", pid, "members", "Updated members of "+p.Name, map[string]any{"user_ids": ids}, me.ID)
	})
	if err != nil {
		return err
	}
	out, err := s.members(r.Context(), pid)
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

// ---- login throttling ----

// loginLimiter slows down password guessing. Failures are counted per email address
// and per client IP over a sliding window; once over the limit, further attempts are
// refused until the window passes. State is in memory, per server process.
type loginLimiter struct {
	mu       sync.Mutex
	failures map[string][]time.Time
	window   time.Duration
	perEmail int
	perIP    int
	now      func() time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{failures: map[string][]time.Time{}, window: 15 * time.Minute, perEmail: 5, perIP: 30, now: time.Now}
}

func (l *loginLimiter) keys(email, ip string) []struct {
	key   string
	limit int
} {
	return []struct {
		key   string
		limit int
	}{{"e:" + email, l.perEmail}, {"i:" + ip, l.perIP}}
}

// recent drops expired entries and returns what is left. Caller holds the lock.
func (l *loginLimiter) recent(key string) []time.Time {
	cutoff := l.now().Add(-l.window)
	ts := l.failures[key]
	i := 0
	for i < len(ts) && ts[i].Before(cutoff) {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.failures, key)
	} else {
		l.failures[key] = ts
	}
	return ts
}

// blocked returns how long the caller must wait, or 0 if they may try.
func (l *loginLimiter) blocked(email, ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	var wait time.Duration
	for _, k := range l.keys(email, ip) {
		ts := l.recent(k.key)
		if len(ts) >= k.limit {
			if d := ts[len(ts)-k.limit].Add(l.window).Sub(l.now()); d > wait {
				wait = d
			}
		}
	}
	return wait
}

func (l *loginLimiter) fail(email, ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	for _, k := range l.keys(email, ip) {
		l.failures[k.key] = append(l.recent(k.key), t)
	}
	if len(l.failures) > 100000 { // memory guard under a spray attack
		l.failures = map[string][]time.Time{}
	}
}

func (l *loginLimiter) succeed(email string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, "e:"+email)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return strings.TrimSpace(host)
}
