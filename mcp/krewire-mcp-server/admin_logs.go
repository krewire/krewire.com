package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type adminLogFile struct {
	Name    string    `json:"name"`
	LogID   string    `json:"log_id"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
}

type adminPrincipal struct {
	Email         string   `json:"email"`
	Roles         []string `json:"roles"`
	PlatformRoles []string `json:"platform_roles"`
	Permissions   []string `json:"permissions"`
}

func (p adminPrincipal) isAdmin() bool {
	for _, r := range p.PlatformRoles {
		if r == "superadmin" || r == "support_admin" {
			return true
		}
	}
	for _, r := range p.Roles {
		if r == "superadmin" || r == "org_admin" {
			return true
		}
	}
	for _, perm := range p.Permissions {
		if perm == "*:*" || perm == "admin:logs" || perm == "admin:*" {
			return true
		}
	}
	return false
}

func mountAdminLogs(mux *http.ServeMux) {
	h := newAdminLogsHandler()
	mux.HandleFunc("/admin/logs", h.serveHTTP)
	mux.HandleFunc("/admin/logs/", h.serveHTTP)
}

type adminLogsHandler struct {
	logDir        string
	authURL       string
	authPublicURL string
	client        *http.Client
}

func newAdminLogsHandler() *adminLogsHandler {
	dir := strings.TrimSpace(os.Getenv("KREWIRE_LOG_DIR"))
	if dir == "" {
		dir = filepath.Join("storage", "logs")
	}
	authURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AUTH_URL")), "/")
	if authURL == "" {
		authURL = "https://auth.krewire.com"
	}
	pubURL := strings.TrimRight(strings.TrimSpace(os.Getenv("AUTH_PUBLIC_URL")), "/")
	if pubURL == "" {
		pubURL = "https://auth.krewire.com"
	}
	return &adminLogsHandler{
		logDir:        dir,
		authURL:       authURL,
		authPublicURL: pubURL,
		client:        &http.Client{Timeout: 5 * time.Second},
	}
}

func (h *adminLogsHandler) authenticate(r *http.Request) (adminPrincipal, int, error) {
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(authz), "bearer ") {
		key := strings.TrimSpace(authz[len("bearer "):])
		body, _ := json.Marshal(map[string]string{
			"api_key":  key,
			"resource": "admin",
			"action":   "read",
		})
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, h.authURL+"/api/api-keys/verify", bytes.NewReader(body))
		if err != nil {
			return adminPrincipal{}, http.StatusBadGateway, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := h.client.Do(req)
		if err != nil {
			return adminPrincipal{}, http.StatusBadGateway, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return adminPrincipal{}, http.StatusUnauthorized, fmt.Errorf("api key rejected")
		}
		var out struct {
			Valid         bool     `json:"valid"`
			Email         string   `json:"email"`
			Roles         []string `json:"roles"`
			PlatformRoles []string `json:"platform_roles"`
			Permissions   []string `json:"permissions"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Valid {
			return adminPrincipal{}, http.StatusUnauthorized, fmt.Errorf("invalid api key")
		}
		p := adminPrincipal{Email: out.Email, Roles: out.Roles, PlatformRoles: out.PlatformRoles, Permissions: out.Permissions}
		if !p.isAdmin() {
			return p, http.StatusForbidden, fmt.Errorf("admin role required")
		}
		return p, http.StatusOK, nil
	}

	cookie, err := r.Cookie("krewire_session")
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return adminPrincipal{}, http.StatusUnauthorized, fmt.Errorf("missing session")
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, h.authURL+"/api/userinfo", nil)
	if err != nil {
		return adminPrincipal{}, http.StatusBadGateway, err
	}
	req.AddCookie(cookie)
	resp, err := h.client.Do(req)
	if err != nil {
		return adminPrincipal{}, http.StatusBadGateway, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return adminPrincipal{}, http.StatusUnauthorized, fmt.Errorf("invalid session")
	}
	var p adminPrincipal
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return adminPrincipal{}, http.StatusUnauthorized, err
	}
	if !p.isAdmin() {
		return p, http.StatusForbidden, fmt.Errorf("admin role required")
	}
	return p, http.StatusOK, nil
}

func (h *adminLogsHandler) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	wantsJSON := r.URL.Query().Get("format") == "json" ||
		(!strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") &&
			strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json"))

	principal, status, err := h.authenticate(r)
	if err != nil {
		if status == http.StatusUnauthorized && !wantsJSON {
			loginURL := h.authPublicURL + "/login?return_to=" + url.QueryEscape("https://krewire.com/admin/logs/")
			http.Redirect(w, r, loginURL, http.StatusFound)
			return
		}
		if wantsJSON {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>%d — Access Denied | Krewire</title><style>body{margin:0;font-family:system-ui,sans-serif;background:#0b0d12;color:#e5e7eb;display:flex;min-height:100vh;align-items:center;justify-content:center}.card{max-width:28rem;background:#131722;border:1px solid #232a3b;border-radius:1rem;padding:2rem}a{color:#60a5fa}</style></head><body><main class="card"><h1>Access Denied</h1><p>%s</p><p><a href="/">Back to Home</a></p></main></body></html>`, status, html.EscapeString(err.Error()))
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	files, _ := listAdminLogFiles(h.logDir, query)

	selected := strings.TrimSpace(r.URL.Query().Get("file"))
	if selected == "" && len(files) > 0 {
		selected = files[0].Name
	}
	var content string
	if selected != "" {
		if raw, err := readAdminLogFile(h.logDir, selected); err == nil {
			content = raw
		} else {
			selected = ""
		}
	}

	if wantsJSON {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user":     principal.Email,
			"dir":      h.logDir,
			"files":    files,
			"selected": selected,
			"content":  content,
		})
		return
	}

	renderAdminLogsHTML(w, principal.Email, h.logDir, query, files, selected, content)
}

func listAdminLogFiles(dir, query string) ([]adminLogFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []adminLogFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !isSafeAdminLogName(name) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(name), q) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, adminLogFile{
			Name:    name,
			LogID:   extractAdminLogID(name),
			Size:    info.Size(),
			ModTime: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModTime.Equal(out[j].ModTime) {
			return out[i].Name > out[j].Name
		}
		return out[i].ModTime.After(out[j].ModTime)
	})
	return out, nil
}

func readAdminLogFile(dir, name string) (string, error) {
	clean := filepath.Base(strings.TrimSpace(name))
	if clean != name || !isSafeAdminLogName(clean) {
		return "", os.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func isSafeAdminLogName(name string) bool {
	return strings.HasPrefix(name, "krewire_") && strings.HasSuffix(name, ".log") && !strings.ContainsAny(name, `/\`)
}

func extractAdminLogID(name string) string {
	trimmed := strings.TrimSuffix(strings.TrimPrefix(name, "krewire_"), ".log")
	if idx := strings.IndexByte(trimmed, '_'); idx >= 0 && idx+1 < len(trimmed) {
		return trimmed[idx+1:]
	}
	return trimmed
}

func renderAdminLogsHTML(w http.ResponseWriter, email, dir, query string, files []adminLogFile, selected, content string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	var rows strings.Builder
	for _, f := range files {
		active := ""
		if f.Name == selected {
			active = ` class="active"`
		}
		fmt.Fprintf(&rows, `<tr%s><td><a href="/admin/logs/?file=%s&q=%s">%s</a></td><td><code>%s</code></td><td>%d B</td><td>%s</td></tr>`,
			active,
			url.QueryEscape(f.Name),
			url.QueryEscape(query),
			html.EscapeString(f.Name),
			html.EscapeString(f.LogID),
			f.Size,
			f.ModTime.Format("2006-01-02 15:04:05 UTC"),
		)
	}
	if len(files) == 0 {
		rows.WriteString(`<tr><td colspan="4" class="empty">No server log files found in ` + html.EscapeString(dir) + `.</td></tr>`)
	}

	viewer := `<div class="empty">Select a log file to inspect its contents.</div>`
	if selected != "" {
		viewer = fmt.Sprintf(`<div class="viewer-head"><strong>%s</strong></div><pre>%s</pre>`,
			html.EscapeString(selected), html.EscapeString(content))
	}

	_, _ = io.WriteString(w, fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Server Logs — Krewire Admin</title>
<style>
  body { margin: 0; font-family: ui-sans-serif, system-ui, -apple-system, sans-serif; background: #0b0d12; color: #e5e7eb; padding: 1.5rem; }
  .wrap { max-width: 72rem; margin: 0 auto; }
  header { display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap; margin-bottom: 1.25rem; }
  h1 { margin: 0; font-size: 1.4rem; }
  .muted { color: #94a3b8; font-size: .875rem; }
  form { display: flex; gap: .5rem; margin-bottom: 1rem; }
  input[type=search] { flex: 1; padding: .55rem .8rem; border-radius: .5rem; border: 1px solid #263044; background: #131722; color: #f8fafc; }
  button { padding: .55rem 1rem; border-radius: .5rem; border: 0; background: #2563eb; color: #fff; font-weight: 600; cursor: pointer; }
  .grid { display: grid; grid-template-columns: 1fr; gap: 1rem; }
  .panel { background: #131722; border: 1px solid #232a3b; border-radius: .75rem; overflow: hidden; }
  table { width: 100%%; border-collapse: collapse; font-size: .875rem; }
  th, td { text-align: left; padding: .65rem .9rem; border-bottom: 1px solid #1e2536; }
  th { color: #94a3b8; font-weight: 600; }
  tr.active { background: rgba(37,99,235,.15); }
  a { color: #60a5fa; text-decoration: none; }
  pre { margin: 0; padding: 1rem; overflow-x: auto; font-size: .82rem; line-height: 1.5; background: #090b10; color: #cbd5e1; }
  .viewer-head { padding: .75rem 1rem; border-bottom: 1px solid #1e2536; font-size: .9rem; }
  .empty { padding: 1.25rem; color: #94a3b8; text-align: center; }
</style>
</head>
<body>
  <div class="wrap">
    <header>
      <div>
        <h1>Krewire Server Logs</h1>
        <div class="muted">Directory: <code>%s</code> · Signed in as %s</div>
      </div>
      <a href="/admin/logs/?format=json">JSON</a>
    </header>
    <form method="GET" action="/admin/logs/">
      <input type="search" name="q" value="%s" placeholder="Filter by filename or LogID...">
      <button type="submit">Filter</button>
    </form>
    <div class="grid">
      <div class="panel">
        <table>
          <thead><tr><th>File</th><th>Log ID</th><th>Size</th><th>Modified</th></tr></thead>
          <tbody>%s</tbody>
        </table>
      </div>
      <div class="panel">%s</div>
    </div>
  </div>
</body>
</html>`,
		html.EscapeString(dir),
		html.EscapeString(email),
		html.EscapeString(query),
		rows.String(),
		viewer,
	))
}
