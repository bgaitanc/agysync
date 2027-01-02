package webui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/bgaitanc/agysync/internal/app"
)

// Options configures a local loopback Web UI server.
type Options struct {
	Service       *app.Service
	Version       string
	Locale        string
	LangPinned    bool
	Port          int
	NoOpen        bool
	OpenBrowserFn func(string) error
	Out           io.Writer
	Err           io.Writer
}

// Server serves the embedded Vue 3 SPA and REST/SSE API on 127.0.0.1.
type Server struct {
	svc           *app.Service
	version       string
	langPinned    bool
	portReq       int
	noOpen        bool
	openBrowserFn func(string) error
	out           io.Writer
	errOut        io.Writer

	token   string
	jobs    *JobManager
	baseCtx context.Context
	spa     http.Handler

	mu     sync.Mutex
	locale string
	port   int
}

// NewServer constructs a loopback Web UI Server with a fresh cryptographic session token.
func NewServer(opts Options) (*Server, error) {
	if opts.Service == nil {
		return nil, errors.New("webui: Service is required")
	}
	tok, err := newSessionToken()
	if err != nil {
		return nil, err
	}
	locale := opts.Locale
	if locale == "" {
		locale = "en"
	}
	openFn := opts.OpenBrowserFn
	if openFn == nil {
		openFn = OpenBrowser
	}
	return &Server{
		svc:           opts.Service,
		version:       opts.Version,
		langPinned:    opts.LangPinned,
		portReq:       opts.Port,
		noOpen:        opts.NoOpen,
		openBrowserFn: openFn,
		out:           opts.Out,
		errOut:        opts.Err,
		token:         tok,
		jobs:          NewJobManager(),
		baseCtx:       context.Background(),
		spa:           newSPAHandler(),
		locale:        locale,
	}, nil
}

// Token returns the generated session token for this server instance.
func (s *Server) Token() string {
	return s.token
}

func (s *Server) actualPort() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

func (s *Server) setActualPort(p int) {
	s.mu.Lock()
	s.port = p
	s.mu.Unlock()
}

// Handler returns the complete HTTP handler with loopback security middleware.
func (s *Server) Handler() http.Handler {
	rootMux := http.NewServeMux()
	apiMux := http.NewServeMux()
	s.registerAPIRoutes(apiMux)

	rootMux.Handle("/api/", s.requireAPIAuth(apiMux))
	rootMux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			if tok := r.URL.Query().Get("token"); tok != "" {
				if constantTimeTokenEqual(tok, s.token) {
					s.setSessionCookie(w)
					http.Redirect(w, r, "/", http.StatusSeeOther)
					return
				}
				writeJSONError(w, http.StatusUnauthorized, "unauthorized", "invalid session token", "")
				return
			}
		}
		s.spa.ServeHTTP(w, r)
	})

	return s.withSecurityHeaders(rootMux)
}

// Serve binds strictly to 127.0.0.1, notifies onReady with the authenticated URL if provided,
// optionally opens the default browser, and blocks until ctx is cancelled.
func (s *Server) Serve(ctx context.Context, onReady func(authURL string)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.baseCtx = ctx

	addr := fmt.Sprintf("127.0.0.1:%d", s.portReq)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		return errors.New("unexpected listener address type")
	}
	s.setActualPort(tcpAddr.Port)

	authURL := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", tcpAddr.Port, s.token)
	httpSrv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	if onReady != nil {
		onReady(authURL)
	}
	if !s.noOpen && s.openBrowserFn != nil {
		_ = s.openBrowserFn(authURL)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpSrv.Serve(ln)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
