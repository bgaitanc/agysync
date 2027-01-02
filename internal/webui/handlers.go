package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/doctor"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/syncer"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, code, msg, hint string) {
	payload := map[string]string{
		"code":  code,
		"error": msg,
	}
	if hint != "" {
		payload["hint_code"] = hint
	}
	writeJSON(w, status, payload)
}

func writeAppError(w http.ResponseWriter, err error) {
	var pe *ignore.ParseError
	if errors.As(err, &pe) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"code":   "ignore_parse_error",
			"error":  pe.Error(),
			"source": pe.Source,
			"line":   pe.Line,
			"detail": pe.Message,
		})
		return
	}
	status, code, hint := classifyError(err)
	writeJSONError(w, status, code, err.Error(), hint)
}

func decodeJSONBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	if err := dec.Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func (s *Server) registerAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/meta", s.handleMeta)
	mux.HandleFunc("GET /api/v1/antigravity/status", s.handleAntigravityStatus)
	mux.HandleFunc("GET /api/v1/init/defaults", s.handleInitDefaults)
	mux.HandleFunc("POST /api/v1/init", s.handleInit)
	mux.HandleFunc("GET /api/v1/config", s.handleConfigList)
	mux.HandleFunc("PUT /api/v1/config/key", s.handleConfigSet)
	mux.HandleFunc("DELETE /api/v1/config/key", s.handleConfigUnset)
	mux.HandleFunc("GET /api/v1/status", s.handleStatus)
	mux.HandleFunc("POST /api/v1/push", s.handlePush)
	mux.HandleFunc("POST /api/v1/pull", s.handlePull)
	mux.HandleFunc("GET /api/v1/projects", s.handleProjectsList)
	mux.HandleFunc("POST /api/v1/projects/merge", s.handleProjectsMerge)
	mux.HandleFunc("GET /api/v1/backups", s.handleBackupsList)
	mux.HandleFunc("POST /api/v1/backups/restore", s.handleBackupsRestore)
	mux.HandleFunc("GET /api/v1/ignore", s.handleIgnoreRead)
	mux.HandleFunc("POST /api/v1/ignore/init", s.handleIgnoreInit)
	mux.HandleFunc("PUT /api/v1/ignore", s.handleIgnoreSave)
	mux.HandleFunc("GET /api/v1/ignore/show", s.handleIgnoreShow)
	mux.HandleFunc("POST /api/v1/ignore/check", s.handleIgnoreCheck)
	mux.HandleFunc("GET /api/v1/conversations", s.handleConversationsList)
	mux.HandleFunc("POST /api/v1/export-md", s.handleExportMarkdown)
	mux.HandleFunc("GET /api/v1/help/man", s.handleHelpMan)
	mux.HandleFunc("POST /api/v1/doctor", s.handleDoctor)
	mux.HandleFunc("POST /api/v1/jobs/{id}/cancel", s.handleJobCancel)
	mux.HandleFunc("GET /api/v1/fs/browse", s.handleFSBrowse)
	mux.HandleFunc("GET /api/v1/events", s.handleEvents)
}

func (s *Server) configExists() (bool, string) {
	cfgPath, err := s.svc.ResolveConfigPath()
	if err != nil {
		return false, ""
	}
	_, err = os.Stat(cfgPath)
	return err == nil, cfgPath
}

func (s *Server) makeHooks(emit func(evType string, payload any)) app.Hooks {
	return app.Hooks{
		OnProgress: func(ev syncer.ProgressEvent) {
			if emit != nil {
				emit("job_progress", ev)
			}
		},
		OnWarning: func(ev syncer.WarningEvent) {
			if emit != nil {
				emit("job_warning", ev)
			}
		},
	}
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	exists, cfgPath := s.configExists()
	s.mu.Lock()
	loc := s.locale
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":       s.version,
		"goos":          runtime.GOOS,
		"goarch":        runtime.GOARCH,
		"locale":        loc,
		"config_exists": exists,
		"config_path":   cfgPath,
		"active_job":    s.jobs.Active(),
	})
}

func (s *Server) handleAntigravityStatus(w http.ResponseWriter, r *http.Request) {
	info, err := s.svc.AntigravityStatus(r.Context())
	if err != nil {
		var missing *app.ConfigMissingError
		if errors.As(err, &missing) {
			writeJSON(w, http.StatusOK, map[string]any{"running": nil, "config_missing": true})
			return
		}
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"running": info})
}

func (s *Server) handleInitDefaults(w http.ResponseWriter, r *http.Request) {
	cfg, cfgPath, err := s.svc.BuildInitConfig(app.InitOptions{})
	if err != nil {
		writeAppError(w, err)
		return
	}
	_, err = os.Stat(cfgPath)
	writeJSON(w, http.StatusOK, map[string]any{
		"config_path":   cfgPath,
		"config":        cfg,
		"config_exists": err == nil,
	})
}

func (s *Server) handleInit(w http.ResponseWriter, r *http.Request) {
	var opts app.InitOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if opts.CloneRepo && strings.TrimSpace(opts.RemoteURL) != "" {
		info, err := s.jobs.StartJob(s.baseCtx, "init", func(ctx context.Context, emit func(string, any)) (any, error) {
			res, err := s.svc.Init(ctx, opts, s.makeHooks(emit))
			if err != nil {
				return nil, err
			}
			if res.RepoErr != nil {
				return res, res.RepoErr
			}
			s.maybeUpdateLocale(res.Config.Language)
			return res, nil
		})
		if err != nil {
			writeAppError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
		return
	}

	res, err := s.svc.Init(r.Context(), opts, app.Hooks{})
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			writeJSONError(w, http.StatusConflict, "config_exists", "config.yaml already exists", "")
			return
		}
		writeAppError(w, err)
		return
	}
	s.maybeUpdateLocale(res.Config.Language)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) maybeUpdateLocale(lang string) {
	if s.langPinned {
		return
	}
	loc, err := i18n.Resolve("", "", lang)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.locale = string(loc)
	s.mu.Unlock()
	s.svc.SetTranslator(i18n.New(loc))
}

func (s *Server) handleConfigList(w http.ResponseWriter, r *http.Request) {
	cfg, cfgPath, err := s.svc.LoadConfig()
	if err != nil {
		writeAppError(w, err)
		return
	}
	entries, _, err := s.svc.ListConfig()
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config_path": cfgPath,
		"config":      cfg,
		"entries":     entries,
	})
}

func (s *Server) handleConfigSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if strings.TrimSpace(body.Key) == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_config", "key is required", "")
		return
	}
	res, err := s.svc.SetConfig(r.Context(), body.Key, body.Value)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if res.Key == "language" {
		s.maybeUpdateLocale(res.Config.Language)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleConfigUnset(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_config", "query parameter 'key' is required", "")
		return
	}
	res, err := s.svc.UnsetConfig(r.Context(), key)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if res.Key == "language" {
		s.maybeUpdateLocale(res.Config.Language)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	noIgnore, _ := strconv.ParseBool(r.URL.Query().Get("no_ignore"))
	rep, cfgPath, err := s.svc.Status(r.Context(), syncer.StatusOptions{NoIgnore: noIgnore}, app.Hooks{})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config_path": cfgPath,
		"report":      rep,
	})
}

func hasUUIDFilter(onlyUUID string, onlyUUIDs []string) bool {
	if strings.TrimSpace(onlyUUID) != "" {
		return true
	}
	for _, u := range onlyUUIDs {
		if strings.TrimSpace(u) != "" {
			return true
		}
	}
	return false
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	var opts syncer.PushOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if (opts.Prune || opts.PruneIgnored) && hasUUIDFilter(opts.OnlyUUID, opts.OnlyUUIDs) {
		writeJSONError(w, http.StatusBadRequest, "invalid_options", "cannot combine prune/prune_ignored with only_uuids", "")
		return
	}
	if opts.Pretend {
		rep, err := s.svc.Push(r.Context(), opts, app.Hooks{})
		if err != nil {
			writeAppError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"report": rep})
		return
	}
	if _, _, err := s.svc.LoadConfig(); err != nil {
		writeAppError(w, err)
		return
	}
	info, err := s.jobs.StartJob(s.baseCtx, "push", func(ctx context.Context, emit func(string, any)) (any, error) {
		return s.svc.Push(ctx, opts, s.makeHooks(emit))
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handlePull(w http.ResponseWriter, r *http.Request) {
	var opts syncer.PullOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if (opts.Prune || opts.PruneIgnored) && hasUUIDFilter(opts.OnlyUUID, opts.OnlyUUIDs) {
		writeJSONError(w, http.StatusBadRequest, "invalid_options", "cannot combine prune/prune_ignored with only_uuids", "")
		return
	}
	if opts.Pretend {
		rep, err := s.svc.Pull(r.Context(), opts, app.Hooks{})
		if err != nil {
			writeAppError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"report": rep})
		return
	}
	if _, _, err := s.svc.LoadConfig(); err != nil {
		writeAppError(w, err)
		return
	}
	if running, rErr := s.svc.AntigravityStatus(r.Context()); rErr == nil && running != nil {
		writeJSONError(w, http.StatusConflict, "antigravity_running", "Antigravity is running; close it before pulling", "")
		return
	}
	info, err := s.jobs.StartJob(s.baseCtx, "pull", func(ctx context.Context, emit func(string, any)) (any, error) {
		return s.svc.Pull(ctx, opts, s.makeHooks(emit))
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handleProjectsList(w http.ResponseWriter, r *http.Request) {
	items, cfg, err := s.svc.ListProjects(r.Context(), app.Hooks{})
	if err != nil {
		writeAppError(w, err)
		return
	}
	if items == nil {
		items = []syncer.ProjectListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config_dir": cfg.ConfigDir,
		"projects":   items,
	})
}

func (s *Server) handleProjectsMerge(w http.ResponseWriter, r *http.Request) {
	var opts syncer.MergeProjectsOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if opts.Pretend {
		rep, err := s.svc.MergeProjects(r.Context(), opts, app.Hooks{})
		if err != nil {
			writeAppError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"report": rep})
		return
	}
	if _, _, err := s.svc.LoadConfig(); err != nil {
		writeAppError(w, err)
		return
	}
	if running, rErr := s.svc.AntigravityStatus(r.Context()); rErr == nil && running != nil {
		writeJSONError(w, http.StatusConflict, "antigravity_running", "Antigravity is running; close it before merging projects", "")
		return
	}
	info, err := s.jobs.StartJob(s.baseCtx, "merge_projects", func(ctx context.Context, emit func(string, any)) (any, error) {
		return s.svc.MergeProjects(ctx, opts, s.makeHooks(emit))
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handleBackupsList(w http.ResponseWriter, r *http.Request) {
	list, backupDir, err := s.svc.ListBackups()
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backup_dir": backupDir,
		"backups":    list,
	})
}

func (s *Server) handleBackupsRestore(w http.ResponseWriter, r *http.Request) {
	var opts app.RestoreBackupOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if strings.TrimSpace(opts.Target) == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_target", "target backup timestamp is required", "")
		return
	}
	if _, _, err := s.svc.LoadConfig(); err != nil {
		writeAppError(w, err)
		return
	}
	if running, rErr := s.svc.AntigravityStatus(r.Context()); rErr == nil && running != nil {
		writeJSONError(w, http.StatusConflict, "antigravity_running", "Antigravity is running; close it before restoring", "")
		return
	}
	info, err := s.jobs.StartJob(s.baseCtx, "restore_backup", func(ctx context.Context, emit func(string, any)) (any, error) {
		bp, err := s.svc.RestoreBackup(ctx, opts, s.makeHooks(emit))
		if err != nil {
			return nil, err
		}
		return map[string]string{"backup_path": bp}, nil
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handleIgnoreRead(w http.ResponseWriter, r *http.Request) {
	local, _ := strconv.ParseBool(r.URL.Query().Get("local"))
	res, err := s.svc.IgnoreRead(local)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIgnoreInit(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Local  bool   `json:"local"`
		Force  bool   `json:"force"`
		Locale string `json:"locale"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	loc := strings.TrimSpace(body.Locale)
	if loc == "" {
		s.mu.Lock()
		loc = s.locale
		s.mu.Unlock()
	}
	if _, err := s.svc.IgnoreInit(body.Local, body.Force, loc); err != nil {
		if errors.Is(err, os.ErrExist) {
			writeJSONError(w, http.StatusConflict, "ignore_exists", ".agysyncignore already exists", "")
			return
		}
		writeAppError(w, err)
		return
	}
	content, err := s.svc.IgnoreRead(body.Local)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

func (s *Server) handleIgnoreSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Local   bool   `json:"local"`
		Content string `json:"content"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	res, err := s.svc.IgnoreSaveAndValidate(body.Local, body.Content)
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIgnoreShow(w http.ResponseWriter, r *http.Request) {
	local, _ := strconv.ParseBool(r.URL.Query().Get("local"))
	res, err := s.svc.IgnoreShow(local)
	if err != nil {
		writeAppError(w, err)
		return
	}
	if res.Rules == nil {
		res.Rules = []ignore.Rule{}
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleIgnoreCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		OS         string   `json:"os"`
		Machine    string   `json:"machine"`
		Tags       []string `json:"tags"`
		UseCustom  bool     `json:"use_custom"`
		IncludeAll bool     `json:"include_all"`
		Filters    []string `json:"filters"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	opts := syncer.CheckIgnoreOptions{
		IncludeAll: body.IncludeAll,
		Filters:    body.Filters,
	}
	if body.UseCustom || strings.TrimSpace(body.OS) != "" || strings.TrimSpace(body.Machine) != "" || len(body.Tags) > 0 {
		cfg, _, err := s.svc.LoadConfig()
		if err != nil {
			writeAppError(w, err)
			return
		}
		effOS := runtime.GOOS
		if strings.TrimSpace(body.OS) != "" {
			normOS, ok := ignore.NormalizeOS(body.OS)
			if !ok {
				writeJSONError(w, http.StatusBadRequest, "invalid_env", fmt.Sprintf("unknown OS %q", body.OS), "")
				return
			}
			effOS = normOS
		}
		effMachine := cfg.MachineName
		if strings.TrimSpace(body.Machine) != "" {
			effMachine = strings.TrimSpace(body.Machine)
		}
		effTags := cfg.Tags
		if body.UseCustom || body.Tags != nil {
			effTags = body.Tags
		}
		env := ignore.NewEnv(effOS, effMachine, effTags)
		opts.EnvOverride = &env
	}
	rep, err := s.svc.IgnoreCheck(r.Context(), opts, app.Hooks{})
	if err != nil {
		writeAppError(w, err)
		return
	}
	if rep.Items == nil {
		rep.Items = []syncer.CheckIgnoreItem{}
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleConversationsList(w http.ResponseWriter, r *http.Request) {
	items, err := s.svc.ListConversations(r.Context(), app.Hooks{})
	if err != nil {
		writeAppError(w, err)
		return
	}
	if items == nil {
		items = []syncer.ConvBrief{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conversations": items,
	})
}

func (s *Server) handleExportMarkdown(w http.ResponseWriter, r *http.Request) {
	var opts syncer.ExportMarkdownOptions
	if err := decodeJSONBody(r, &opts); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid_json", err.Error(), "")
		return
	}
	if strings.TrimSpace(opts.OutDir) == "" {
		writeJSONError(w, http.StatusBadRequest, "invalid_out_dir", "out_dir is required", "")
		return
	}
	info, err := s.jobs.StartJob(s.baseCtx, "export_markdown", func(ctx context.Context, emit func(string, any)) (any, error) {
		files, err := s.svc.ExportMarkdown(ctx, opts, s.makeHooks(emit))
		if err != nil {
			return nil, err
		}
		if files == nil {
			files = []string{}
		}
		return map[string]any{
			"out_dir": opts.OutDir,
			"files":   files,
			"count":   len(files),
		}, nil
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handleHelpMan(w http.ResponseWriter, r *http.Request) {
	loc := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("locale")))
	if loc == "" {
		s.mu.Lock()
		loc = s.locale
		s.mu.Unlock()
	}
	if strings.HasPrefix(loc, "es") {
		loc = "es"
	} else {
		loc = "en"
	}
	doc := parseManDocument(loc, manpages.ForLocale(loc))
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	info, err := s.jobs.StartJob(s.baseCtx, "doctor", func(ctx context.Context, emit func(string, any)) (any, error) {
		rep := s.svc.Doctor(ctx, app.DoctorOptions{
			ResolvedColor: "never",
			OnItem: func(it doctor.CheckItem) {
				emit("doctor_item", it)
			},
		}, s.makeHooks(emit))
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		return rep, nil
	})
	if err != nil {
		writeAppError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": info})
}

func (s *Server) handleJobCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	canceled := s.jobs.Cancel(id)
	writeJSON(w, http.StatusOK, map[string]any{"canceled": canceled})
}

func (s *Server) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	reqPath := r.URL.Query().Get("path")
	showHidden, _ := strconv.ParseBool(r.URL.Query().Get("show_hidden"))
	res, err := BrowseDir(reqPath, showHidden)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "browse_failed", err.Error(), "")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "no_flusher", "streaming unsupported", "")
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	writeEvent := func(ev SSEEvent) bool {
		raw, err := json.Marshal(ev)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	ch, unsub := s.jobs.Subscribe(r.Context())
	defer unsub()

	if !writeEvent(SSEEvent{
		Type:      "connected",
		Payload:   map[string]any{"active_job": s.jobs.Active()},
		Timestamp: time.Now().UTC(),
	}) {
		return
	}

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.baseCtx.Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if !writeEvent(ev) {
				return
			}
		case <-ticker.C:
			if !writeEvent(SSEEvent{Type: "heartbeat", Timestamp: time.Now().UTC()}) {
				return
			}
		}
	}
}
