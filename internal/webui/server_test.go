package webui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/safety"
)

func newTestWebServer(t *testing.T, running *safety.RunningProcessInfo) (*Server, *httptest.Server, string) {
	t.Helper()
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "agysync", "config.yaml")
	agyDir := filepath.Join(tmp, "gemini", "antigravity")
	cfgDir := filepath.Join(tmp, "gemini", "config")
	repoDir := filepath.Join(tmp, "repo")
	backupDir := filepath.Join(tmp, "backups")
	for _, d := range []string{agyDir, filepath.Join(cfgDir, "projects"), repoDir, backupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	svc := app.NewService(app.Options{
		ConfigPath:        cfgPath,
		Translator:        i18n.New(i18n.LocaleEn),
		NonInteractiveGit: true,
		RunningChecker: func(string) (*safety.RunningProcessInfo, error) {
			return running, nil
		},
	})
	if _, err := svc.Init(context.Background(), app.InitOptions{
		Language:       "en",
		MachineName:    "web-test",
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		Branch:         "main",
	}, app.Hooks{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetConfig(context.Background(), "backup_dir", backupDir); err != nil {
		t.Fatal(err)
	}

	srv, err := NewServer(Options{
		Service: svc,
		Version: "test-1.0.0",
		Locale:  "en",
		NoOpen:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	if tcpAddr, ok := ts.Listener.Addr().(*net.TCPAddr); ok {
		srv.setActualPort(tcpAddr.Port)
	}
	t.Cleanup(ts.Close)
	return srv, ts, tmp
}

func doAPI(t *testing.T, ts *httptest.Server, method, path string, cookie *http.Cookie, headers map[string]string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func authCookie(t *testing.T, srv *Server, ts *httptest.Server) *http.Cookie {
	t.Helper()
	resp := doAPI(t, ts, http.MethodGet, "/?token="+srv.Token(), nil, nil, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("token exchange status = %d, want 303", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Fatalf("redirect Location = %q, want /", loc)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookieName {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
				t.Fatalf("unexpected cookie flags: HttpOnly=%v SameSite=%v", c.HttpOnly, c.SameSite)
			}
			return c
		}
	}
	t.Fatalf("missing session cookie")
	return nil
}

func TestSecurityTokenCookieHostOriginAndCSRF(t *testing.T) {
	srv, ts, _ := newTestWebServer(t, nil)

	// 1. Missing session -> 401
	resp := doAPI(t, ts, http.MethodGet, "/api/v1/meta", nil, nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated meta status = %d, want 401", resp.StatusCode)
	}

	// 2. Invalid token -> 401
	resp = doAPI(t, ts, http.MethodGet, "/?token=wrong", nil, nil, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token status = %d, want 401", resp.StatusCode)
	}

	// 3. Valid token exchange -> 303 + HttpOnly SameSite=Strict cookie
	cookie := authCookie(t, srv, ts)

	// 4. DNS rebinding Host -> 403
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/meta", nil)
	req.Host = "evil.example.com:1234"
	req.AddCookie(cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("evil Host status = %d, want 403", res.StatusCode)
	}

	// 5. Missing CSRF header on mutation -> 403
	resp = doAPI(t, ts, http.MethodPut, "/api/v1/config/key", cookie, nil, map[string]string{"key": "machine_name", "value": "x"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d, want 403", resp.StatusCode)
	}

	// 6. Cross-origin Origin header -> 403
	resp = doAPI(t, ts, http.MethodPut, "/api/v1/config/key", cookie, map[string]string{
		csrfHeaderName: csrfHeaderValue,
		"Origin":       "https://attacker.example",
	}, map[string]string{"key": "machine_name", "value": "x"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad Origin status = %d, want 403", resp.StatusCode)
	}

	// 7. Valid authenticated GET /api/v1/meta
	resp = doAPI(t, ts, http.MethodGet, "/api/v1/meta", cookie, nil, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("meta status = %d, want 200", resp.StatusCode)
	}
	var meta map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		t.Fatal(err)
	}
	if meta["version"] != "test-1.0.0" || meta["config_exists"] != true {
		t.Fatalf("unexpected meta payload: %+v", meta)
	}
}

func TestConfigFSBrowseProjectsBackupsAndRunningConflicts(t *testing.T) {
	srv, ts, tmp := newTestWebServer(t, &safety.RunningProcessInfo{
		PID:        4242,
		FileName:   "hub.json",
		ReasonKind: safety.ReasonActivePID,
	})
	cookie := authCookie(t, srv, ts)
	csrf := map[string]string{csrfHeaderName: csrfHeaderValue}

	// PUT & DELETE config
	resp := doAPI(t, ts, http.MethodPut, "/api/v1/config/key", cookie, csrf, map[string]string{"key": "tags", "value": "work,linux"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT tags status = %d, want 200", resp.StatusCode)
	}
	resp = doAPI(t, ts, http.MethodDelete, "/api/v1/config/key?key=tags", cookie, csrf, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE tags status = %d, want 200", resp.StatusCode)
	}

	// fs/browse hides dotfiles by default and shows them when show_hidden=true
	browseRoot := filepath.Join(tmp, "browse")
	if err := os.MkdirAll(filepath.Join(browseRoot, "Visible"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(browseRoot, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(browseRoot, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp = doAPI(t, ts, http.MethodGet, "/api/v1/fs/browse?path="+browseRoot, cookie, nil, nil)
	var b1 BrowseResult
	if err := json.NewDecoder(resp.Body).Decode(&b1); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(b1.Entries) != 1 || b1.Entries[0].Name != "Visible" {
		t.Fatalf("expected only Visible dir when show_hidden=false, got %+v", b1.Entries)
	}

	resp = doAPI(t, ts, http.MethodGet, "/api/v1/fs/browse?path="+browseRoot+"&show_hidden=true", cookie, nil, nil)
	var b2 BrowseResult
	if err := json.NewDecoder(resp.Body).Decode(&b2); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(b2.Entries) != 2 {
		t.Fatalf("expected 2 dirs when show_hidden=true, got %+v", b2.Entries)
	}

	// Pull and Restore blocked with 409 when Antigravity is running
	resp = doAPI(t, ts, http.MethodPost, "/api/v1/pull", cookie, csrf, map[string]any{"pretend": false})
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("pull while running status = %d, want 409", resp.StatusCode)
	}
	resp = doAPI(t, ts, http.MethodPost, "/api/v1/backups/restore", cookie, csrf, map[string]any{"target": "latest"})
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("restore while running status = %d, want 409", resp.StatusCode)
	}

	// Projects & backups listing
	for _, ep := range []string{"/api/v1/projects", "/api/v1/backups", "/api/v1/status"} {
		resp = doAPI(t, ts, http.MethodGet, ep, cookie, nil, nil)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", ep, resp.StatusCode)
		}
	}
}

func TestDoctorSSEStreamAndJobCancel(t *testing.T) {
	srv, ts, _ := newTestWebServer(t, nil)
	cookie := authCookie(t, srv, ts)
	csrf := map[string]string{csrfHeaderName: csrfHeaderValue}

	// Open SSE stream
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	req.AddCookie(cookie)
	sseResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if !strings.HasPrefix(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", sseResp.Header.Get("Content-Type"))
	}

	// Trigger doctor job
	resp := doAPI(t, ts, http.MethodPost, "/api/v1/doctor", cookie, csrf, map[string]any{})
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/v1/doctor status = %d, want 202", resp.StatusCode)
	}

	scanner := bufio.NewScanner(sseResp.Body)
	sawDoctorItem := false
	sawCompleted := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: doctor_item") {
			sawDoctorItem = true
		}
		if strings.HasPrefix(line, "event: job_completed") {
			sawCompleted = true
			break
		}
	}
	if !sawDoctorItem || !sawCompleted {
		t.Fatalf("expected doctor_item and job_completed SSE events, got item=%v completed=%v", sawDoctorItem, sawCompleted)
	}

	// Test real job cancellation via JobManager
	started := make(chan struct{})
	info, err := srv.jobs.StartJob(context.Background(), "slow", func(jctx context.Context, _ func(string, any)) (any, error) {
		close(started)
		<-jctx.Done()
		return nil, jctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started

	// Concurrent job rejected with ErrOperationInProgress
	if _, err := srv.jobs.StartJob(context.Background(), "other", func(context.Context, func(string, any)) (any, error) {
		return nil, nil
	}); err == nil {
		t.Fatalf("expected concurrent StartJob error")
	}

	cancelResp := doAPI(t, ts, http.MethodPost, "/api/v1/jobs/"+info.ID+"/cancel", cookie, csrf, nil)
	var cancelBody struct {
		Canceled bool `json:"canceled"`
	}
	if err := json.NewDecoder(cancelResp.Body).Decode(&cancelBody); err != nil {
		t.Fatal(err)
	}
	cancelResp.Body.Close()
	if !cancelBody.Canceled {
		t.Fatalf("expected canceled=true")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if act := srv.jobs.Active(); act != nil && act.Status == "canceled" {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected job status canceled, got %+v", srv.jobs.Active())
}
