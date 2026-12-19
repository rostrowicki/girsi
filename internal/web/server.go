// Package web serves girsi's local web UI: embedded static files, a JSON API and an SSE event stream
// on top of the same core as the TUI. It only listens on loopback and requires a per-run token.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/rostrowicki/girsi/internal/core"
	"github.com/rostrowicki/girsi/internal/theme"
)

//go:embed static
var staticFS embed.FS

const (
	cookieName = "girsi_session"
	maxBody    = 64 << 10
)

type Server struct {
	c     *core.Core
	token string
	hosts map[string]struct{} // accepted Host header values
	quit  func()
}

// New creates a server with a random token. quit is called when the user runs /quit from the UI.
func New(c *core.Core, quit func()) (*Server, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, err
	}
	return &Server{c: c, token: hex.EncodeToString(b[:]), quit: quit}, nil
}

// Token returns the secret that must be presented once via ?t= to obtain a session cookie.
func (s *Server) Token() string { return s.token }

// ListenAndServe binds addr (must be loopback), calls ready with the login URL and serves until ctx ends.
func (s *Server) ListenAndServe(ctx context.Context, addr string, ready func(loginURL string)) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: use a loopback IP such as 127.0.0.1", host)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.Serve(ctx, ln, ready)
}

// Serve serves on ln, which must be a loopback listener.
func (s *Server) Serve(ctx context.Context, ln net.Listener, ready func(loginURL string)) error {
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	own := net.JoinHostPort(host, port)
	s.hosts = map[string]struct{}{own: {}, "127.0.0.1:" + port: {}, "localhost:" + port: {}, "[::1]:" + port: {}}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
		srv.Close() // SSE streams
	}()
	if ready != nil {
		ready("http://" + own + "/?t=" + s.token)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler returns the HTTP handler; hosts must be set (done by Serve) for requests to be accepted.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/lines", s.handleLines)
	mux.HandleFunc("POST /api/read", s.handleRead)
	mux.HandleFunc("POST /api/exec", s.handleExec)
	mux.HandleFunc("POST /api/complete", s.handleComplete)
	mux.HandleFunc("GET /api/config", s.handleConfigGet)
	mux.HandleFunc("POST /api/config", s.handleConfigSet)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/nicks", s.handleNicks)
	mux.HandleFunc("GET /api/theme", s.handleTheme)
	mux.HandleFunc("GET /api/scopes", s.handleScopes)
	return s.guard(mux)
}

// guard enforces Host (DNS rebinding), session cookie auth, same-origin for writes and security headers.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.hosts[r.Host]; !ok {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https://static-cdn.jtvnw.net; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")

		if t := r.URL.Query().Get("t"); t != "" && r.Method == http.MethodGet {
			if !s.tokenOK(t) {
				http.Error(w, "invalid token", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		ck, err := r.Cookie(cookieName)
		if err != nil || !s.tokenOK(ck.Value) {
			http.Error(w, "unauthorized: open the URL printed by `girsi ui` (it contains ?t=...)", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			o, err := url.Parse(r.Header.Get("Origin"))
			if err != nil || o.Host != r.Host {
				http.Error(w, "bad origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) tokenOK(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

type windowDTO struct {
	Net        string `json:"net"`
	Name       string `json:"name"`
	Unread     int    `json:"unread"`
	Highlights int    `json:"highlights"`
	Role       string `json:"role,omitempty"`
}

type stateDTO struct {
	Windows   []windowDTO     `json:"windows"`
	Connected map[string]bool `json:"connected"`
}

type badgeDTO struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type emoteDTO struct {
	ID    string `json:"id"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

type lineDTO struct {
	Time      time.Time  `json:"time"`
	Kind      string     `json:"kind"`
	Nick      string     `json:"nick,omitempty"`
	Color     string     `json:"color,omitempty"`
	Badges    []badgeDTO `json:"badges,omitempty"`
	Emotes    []emoteDTO `json:"emotes,omitempty"`
	Text      string     `json:"text"`
	Bits      int        `json:"bits,omitempty"`
	Highlight bool       `json:"highlight,omitempty"`
	Deleted   bool       `json:"deleted,omitempty"`
}

var kindNames = map[core.LineKind]string{
	core.LineChat: "chat", core.LineAction: "action", core.LineOwn: "own", core.LineOwnAction: "ownaction",
	core.LineNotice: "notice", core.LineStatus: "status", core.LineError: "error",
}

func toLineDTO(l core.Line) lineDTO {
	d := lineDTO{Time: l.Time, Kind: kindNames[l.Kind], Nick: l.Nick, Color: l.Color, Text: l.Text, Bits: l.Bits, Highlight: l.Highlight, Deleted: l.Deleted}
	for _, b := range l.Badges {
		d.Badges = append(d.Badges, badgeDTO{b.Name, b.Version})
	}
	for _, e := range l.Emotes {
		d.Emotes = append(d.Emotes, emoteDTO{e.ID, e.Start, e.End})
	}
	return d
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st := stateDTO{Windows: []windowDTO{}, Connected: map[string]bool{}}
	for _, wi := range s.c.Windows() {
		st.Windows = append(st.Windows, windowDTO{wi.ID.Net, wi.ID.Name, wi.Unread, wi.Highlights, string(wi.Role)})
		st.Connected[wi.ID.Net] = s.c.Connected(wi.ID.Net)
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleLines(w http.ResponseWriter, r *http.Request) {
	id := core.WindowID{Net: r.URL.Query().Get("net"), Name: r.URL.Query().Get("name")}
	lines := s.c.Lines(id)
	out := make([]lineDTO, len(lines))
	for i, l := range lines {
		out[i] = toLineDTO(l)
	}
	writeJSON(w, http.StatusOK, out)
}

type memberDTO struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (s *Server) handleNicks(w http.ResponseWriter, r *http.Request) {
	members := s.c.Members(core.WindowID{Net: r.URL.Query().Get("net"), Name: r.URL.Query().Get("name")})
	out := make([]memberDTO, len(members))
	for i, m := range members {
		out[i] = memberDTO{m.Name, m.Color}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleScopes reports the OAuth scopes of a chatnet's token so the UI can hide commands it cannot run.
// Failures (no token, offline) yield null so the UI treats the scopes as unknown instead of empty.
func (s *Server) handleScopes(w http.ResponseWriter, r *http.Request) {
	scopes, err := s.c.Scopes(r.Context(), r.URL.Query().Get("net"), r.URL.Query().Get("force") == "1")
	if err != nil {
		scopes = nil
	} else if scopes == nil {
		scopes = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"scopes": scopes})
}

func (s *Server) handleTheme(w http.ResponseWriter, r *http.Request) {
	t, _ := s.c.CurrentTheme()
	writeJSON(w, http.StatusOK, struct {
		theme.Theme
		Twitch string   `json:"twitchPurple"`
		Themes []string `json:"themes"`
	}{t, theme.TwitchPurple, theme.Names()})
}

type windowReq struct {
	Net  string `json:"net"`
	Name string `json:"name"`
	Text string `json:"text"`
}

func decodeReq(w http.ResponseWriter, r *http.Request) (windowReq, bool) {
	var req windowReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return req, false
	}
	return req, true
}

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	if req, ok := decodeReq(w, r); ok {
		s.c.MarkRead(core.WindowID{Net: req.Net, Name: req.Name})
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeReq(w, r)
	if !ok {
		return
	}
	err := s.c.Exec(r.Context(), core.WindowID{Net: req.Net, Name: req.Name}, req.Text)
	switch {
	case errors.Is(err, core.ErrQuit):
		writeJSON(w, http.StatusOK, map[string]any{"quit": true})
		if s.quit != nil {
			go s.quit()
		}
	case err != nil:
		// The error was also added to the window as an error line; the client uses this for feedback only.
		writeJSON(w, http.StatusOK, map[string]string{"error": err.Error()})
	default:
		out := map[string]any{}
		if target, ok := core.JoinTarget(core.WindowID{Net: req.Net, Name: req.Name}, req.Text); ok {
			out["focus"] = map[string]string{"net": target.Net, "name": target.Name}
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// handleComplete returns tab-completion candidates for the last word of req.Text.
func (s *Server) handleComplete(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeReq(w, r)
	if !ok {
		return
	}
	start, cands := s.c.Complete(core.WindowID{Net: req.Net, Name: req.Name}, req.Text)
	if cands == nil {
		cands = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"start": start, "candidates": cands})
}

func (s *Server) handleConfigGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.c.ConfigView())
}

type configReq struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// handleConfigSet applies one setting; the response carries the (redacted) status message, never the value.
func (s *Server) handleConfigSet(w http.ResponseWriter, r *http.Request) {
	var req configReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	msg, err := s.c.SetConfig(req.Key, req.Value)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"error": err.Error(), "message": msg})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

type eventDTO struct {
	Kind string   `json:"kind"`
	Net  string   `json:"net"`
	Name string   `json:"name"`
	Line *lineDTO `json:"line,omitempty"`
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	events, cancel := s.c.Subscribe()
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": ok\n\n")
	fl.Flush()

	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-beat.C:
			fmt.Fprint(w, ": ping\n\n")
		case ev := <-events:
			d := eventDTO{Net: ev.Window.Net, Name: ev.Window.Name}
			switch ev.Kind {
			case core.EvLine:
				d.Kind = "line"
				l := toLineDTO(ev.Line)
				d.Line = &l
			case core.EvWindowOpened:
				d.Kind = "opened"
			case core.EvWindowClosed:
				d.Kind = "closed"
			case core.EvNetwork:
				d.Kind = "network"
			case core.EvNicks:
				d.Kind = "nicks"
			case core.EvTheme:
				d.Kind = "theme"
			case core.EvLines:
				d.Kind = "lines"
			case core.EvRole:
				d.Kind = "role"
			}
			b, _ := json.Marshal(d)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fl.Flush()
	}
}
