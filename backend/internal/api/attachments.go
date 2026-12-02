package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/johnnyazzi/greenlight/backend/internal/auth"
	"github.com/johnnyazzi/greenlight/backend/internal/db"
)

// ---- attachments ----

type Attachment struct {
	ID            int64     `json:"id"`
	ProjectID     int64     `json:"project_id"`
	EntityType    string    `json:"entity_type"`
	EntityID      int64     `json:"entity_id"`
	Filename      string    `json:"filename"`
	ContentType   string    `json:"content_type"`
	SizeBytes     int64     `json:"size_bytes"`
	CreatedBy     *int64    `json:"created_by"`
	CreatedByName *string   `json:"created_by_name"`
	CreatedAt     time.Time `json:"created_at"`
	storageKey    string
}

var attachmentEntities = []string{"case", "result", "run"}

// entityProject finds the project an attachable entity belongs to.
func (s *Server) entityProject(ctx context.Context, entityType string, id int64) (int64, error) {
	var q string
	switch entityType {
	case "case":
		q = `SELECT project_id FROM test_cases WHERE id = ?`
	case "run":
		q = `SELECT project_id FROM test_runs WHERE id = ?`
	case "result":
		q = `SELECT r.project_id FROM results x JOIN tests t ON t.id = x.test_id JOIN test_runs r ON r.id = t.run_id WHERE x.id = ?`
	default:
		return 0, badRequest("entity_type must be case, result or run")
	}
	var pid int64
	if err := s.db.QueryRow(ctx, q, id).Scan(&pid); err != nil {
		return 0, httpError{404, entityType + " not found"}
	}
	return pid, s.checkAccess(ctx, pid)
}

const attachmentSelect = `SELECT a.id, a.project_id, a.entity_type, a.entity_id, a.filename, a.content_type, a.size_bytes,
	a.created_by, u.name, a.created_at, a.storage_key FROM attachments a LEFT JOIN users u ON u.id = a.created_by`

func scanAttachment(sc interface{ Scan(...any) error }) (Attachment, error) {
	var a Attachment
	err := sc.Scan(&a.ID, &a.ProjectID, &a.EntityType, &a.EntityID, &a.Filename, &a.ContentType, &a.SizeBytes,
		&a.CreatedBy, &a.CreatedByName, &a.CreatedAt, &a.storageKey)
	return a, err
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request) error {
	et := r.URL.Query().Get("entity_type")
	eid := queryInt(r, "entity_id")
	if !oneOf(et, attachmentEntities) || eid == nil {
		return badRequest("entity_type and entity_id are required")
	}
	if _, err := s.entityProject(r.Context(), et, *eid); err != nil {
		return err
	}
	rows, err := s.db.Query(r.Context(), attachmentSelect+` WHERE a.entity_type = ? AND a.entity_id = ? ORDER BY a.created_at`, et, *eid)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Attachment{}
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return err
		}
		out = append(out, a)
	}
	writeJSON(w, 200, out)
	return rows.Err()
}

func (s *Server) attachmentDir() string { return filepath.Join(s.cfg.DataDir, "attachments") }

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) error {
	maxBytes := s.cfg.MaxUploadMB << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		return badRequest(fmt.Sprintf("upload failed (files are limited to %d MB)", s.cfg.MaxUploadMB))
	}
	et := r.FormValue("entity_type")
	eid, _ := strconv.ParseInt(r.FormValue("entity_id"), 10, 64)
	if !oneOf(et, attachmentEntities) || eid <= 0 {
		return badRequest("entity_type and entity_id are required")
	}
	pid, err := s.entityProject(r.Context(), et, eid)
	if err != nil {
		return err
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return badRequest("file is required")
	}
	defer file.Close()
	if hdr.Size > maxBytes {
		return badRequest(fmt.Sprintf("files are limited to %d MB", s.cfg.MaxUploadMB))
	}
	if err := os.MkdirAll(s.attachmentDir(), 0o750); err != nil {
		return err
	}
	key := auth.RandomKey()
	dst, err := os.OpenFile(filepath.Join(s.attachmentDir(), key), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	size, err := io.Copy(dst, file)
	dst.Close()
	if err != nil {
		os.Remove(dst.Name())
		return err
	}
	name := filepath.Base(strings.ReplaceAll(hdr.Filename, "\\", "/"))
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	ctype := hdr.Header.Get("Content-Type")
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	id, err := s.db.InsertID(r.Context(), "attachments",
		[]string{"project_id", "entity_type", "entity_id", "filename", "content_type", "size_bytes", "storage_key", "created_by", "created_at"},
		pid, et, eid, clip(name, 500), clip(ctype, 255), size, key, currentUser(r).ID, now())
	if err != nil {
		os.Remove(dst.Name())
		return err
	}
	a, err := scanAttachment(s.db.QueryRow(r.Context(), attachmentSelect+` WHERE a.id = ?`, id))
	if err != nil {
		return err
	}
	writeJSON(w, 201, a)
	return nil
}

var inlineTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	a, err := scanAttachment(s.db.QueryRow(r.Context(), attachmentSelect+` WHERE a.id = ?`, id))
	if err != nil {
		return err
	}
	if err := s.checkAccess(r.Context(), a.ProjectID); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(s.attachmentDir(), a.storageKey))
	if err != nil {
		return httpError{404, "file is missing from storage"}
	}
	defer f.Close()
	// Only well-known image types are shown inline; everything else downloads, so
	// uploaded HTML or SVG cannot run script in the app's origin.
	disp, ctype := "attachment", "application/octet-stream"
	if inlineTypes[a.ContentType] {
		disp, ctype = "inline", a.ContentType
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": a.Filename}))
	http.ServeContent(w, r, "", a.CreatedAt, f)
	return nil
}

func (s *Server) deleteAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	a, err := scanAttachment(s.db.QueryRow(r.Context(), attachmentSelect+` WHERE a.id = ?`, id))
	if err != nil {
		return err
	}
	if err := s.checkAccess(r.Context(), a.ProjectID); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM attachments WHERE id = ?`, id); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.attachmentDir(), a.storageKey))
	w.WriteHeader(204)
	return nil
}

// ---- Jira ----

// createJiraIssue files a bug in Jira for a test and returns the new issue key.
func (s *Server) createJiraIssue(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.Jira.PushEnabled() {
		return badRequest("Jira integration is not configured on the server")
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	t, err := s.loadTest(r.Context(), id)
	if err != nil {
		return err
	}
	run, err := s.loadRun(r.Context(), t.RunID)
	if err != nil {
		return err
	}
	var in struct {
		Summary     string `json:"summary"`
		Description string `json:"description"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Summary) == "" {
		in.Summary = "Failed: " + t.Title
	}
	c, err := s.loadCase(r.Context(), t.CaseID)
	if err != nil {
		return err
	}
	var desc strings.Builder
	if in.Description != "" {
		desc.WriteString(in.Description + "\n\n")
	}
	fmt.Fprintf(&desc, "Reported from Greenlight test run R%d (%s), test T%d, case C%d.\n", run.ID, run.Name, t.ID, t.CaseID)
	if c.Preconditions != "" {
		fmt.Fprintf(&desc, "\n*Preconditions*\n%s\n", c.Preconditions)
	}
	if steps := flattenSteps(c.Steps); len(steps) > 0 {
		desc.WriteString("\n*Steps*\n")
		for _, st := range steps {
			fmt.Fprintf(&desc, "# %s", st.Content)
			if st.Expected != "" {
				fmt.Fprintf(&desc, " — expected: %s", st.Expected)
			}
			desc.WriteString("\n")
		}
	}
	if c.ExpectedResult != "" {
		fmt.Fprintf(&desc, "\n*Expected result*\n%s\n", c.ExpectedResult)
	}

	body, _ := json.Marshal(map[string]any{"fields": map[string]any{
		"project":     map[string]string{"key": s.cfg.Jira.ProjectKey},
		"summary":     clip(in.Summary, 250),
		"description": desc.String(),
		"issuetype":   map[string]string{"name": s.cfg.Jira.IssueType},
	}})
	req, err := http.NewRequestWithContext(r.Context(), "POST", s.cfg.Jira.BaseURL+"/rest/api/2/issue", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth(s.cfg.Jira.Email, s.cfg.Jira.APIToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return httpError{502, "could not reach Jira: " + err.Error()}
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return httpError{502, fmt.Sprintf("Jira returned %d: %s", resp.StatusCode, clip(string(respBody), 300))}
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil || out.Key == "" {
		return errors.New("unexpected response from Jira")
	}
	_ = s.db.Tx(r.Context(), func(c db.Conn) error {
		return audit(r.Context(), c, run.ProjectID, "test", t.ID, "jira_issue", "Created Jira issue "+out.Key+" for T"+itoa(t.ID), nil, currentUser(r).ID)
	})
	writeJSON(w, 201, map[string]string{"key": out.Key, "url": s.cfg.Jira.BaseURL + "/browse/" + out.Key})
	return nil
}
