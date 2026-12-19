package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rostrowicki/girsi/internal/config"
	"github.com/rostrowicki/girsi/internal/core"
)

func setup(t *testing.T) (*Server, *httptest.Server, *core.Core) {
	cfg := &config.Config{Chatnets: map[string]config.Chatnet{
		"twitch": {Nick: "me", Address: "127.0.0.1:1", Channels: []string{"#a"}},
	}}
	c := core.New(cfg, core.Options{})
	s, err := New(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	u, _ := url.Parse(ts.URL)
	s.hosts = map[string]struct{}{u.Host: {}}
	return s, ts, c
}

func loggedInClient(t *testing.T, s *Server, ts *httptest.Server) *http.Client {
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	res, err := cl.Get(ts.URL + "/?t=" + s.Token())
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("login status %d", res.StatusCode)
	}
	return cl
}

func TestAuthRequired(t *testing.T) {
	s, ts, _ := setup(t)
	for _, p := range []string{"/", "/api/state", "/api/events", "/app.js"} {
		res, _ := http.Get(ts.URL + p)
		res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	if res, _ := http.Get(ts.URL + "/?t=wrong"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("bad token: %d", res.StatusCode)
	}
	cl := loggedInClient(t, s, ts)
	res, _ := cl.Get(ts.URL + "/")
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "<title>girsi</title>") {
		t.Fatalf("index: %d", res.StatusCode)
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatal("missing CSP")
	}
}

func TestNicksEndpoint(t *testing.T) {
	s, ts, _ := setup(t)
	cl := loggedInClient(t, s, ts)
	res, err := cl.Get(ts.URL + "/api/nicks?net=twitch&name=%23a")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("%d %q", res.StatusCode, b)
	}
}

func TestThemeEndpoint(t *testing.T) {
	s, ts, _ := setup(t)
	cl := loggedInClient(t, s, ts)
	res, err := cl.Get(ts.URL + "/api/theme")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got struct {
		Name         string   `json:"name"`
		Tabs         []string `json:"tabs"`
		TwitchPurple string   `json:"twitchPurple"`
	}
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || got.Name == "" || len(got.Tabs) == 0 || got.TwitchPurple != "#9146FF" {
		t.Fatalf("%d %+v", res.StatusCode, got)
	}
}

func TestConfigAPIRedactsToken(t *testing.T) {
	s, ts, _ := setup(t)
	cl := loggedInClient(t, s, ts)
	post := func(body string) string {
		req, _ := http.NewRequest("POST", ts.URL+"/api/config", strings.NewReader(body))
		req.Header.Set("Origin", ts.URL)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if out := post(`{"key":"twitch.token","value":"oauth:sekret"}`); strings.Contains(out, "sekret") || strings.Contains(out, "error") {
		t.Fatal(out)
	}
	if out := post(`{"key":"twitch.bogus","value":"x"}`); !strings.Contains(out, "error") {
		t.Fatal(out)
	}
	res, _ := cl.Get(ts.URL + "/api/config")
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(b), "sekret") || !strings.Contains(string(b), `"tokenSet":true`) {
		t.Fatal(string(b))
	}
}

func TestCompleteAPI(t *testing.T) {
	s, ts, _ := setup(t)
	cl := loggedInClient(t, s, ts)
	req, _ := http.NewRequest("POST", ts.URL+"/api/complete", strings.NewReader(`{"net":"twitch","name":"#a","text":"/jo"}`))
	req.Header.Set("Origin", ts.URL)
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Start      int      `json:"start"`
		Candidates []string `json:"candidates"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || out.Start != 0 || len(out.Candidates) != 1 || out.Candidates[0] != "/join" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestHostAndOriginChecks(t *testing.T) {
	s, ts, _ := setup(t)
	cl := loggedInClient(t, s, ts)

	req, _ := http.NewRequest("GET", ts.URL+"/api/state", nil)
	req.Host = "evil.example:80"
	if res, _ := cl.Do(req); res.StatusCode != http.StatusForbidden {
		t.Errorf("rebinding host accepted: %d", res.StatusCode)
	}

	post := func(origin string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/api/exec", strings.NewReader(`{"net":"twitch","name":"#a","text":"/help"}`))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := post(""); c != http.StatusForbidden {
		t.Errorf("missing origin: %d", c)
	}
	if c := post("http://evil.example"); c != http.StatusForbidden {
		t.Errorf("foreign origin: %d", c)
	}
	if c := post(ts.URL); c != 200 {
		t.Errorf("same origin: %d", c)
	}
}

func TestStateLinesExecAndEvents(t *testing.T) {
	s, ts, c := setup(t)
	cl := loggedInClient(t, s, ts)

	res, _ := cl.Get(ts.URL + "/api/state")
	var st stateDTO
	json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if len(st.Windows) != 2 || st.Windows[1].Name != "#a" || st.Connected["twitch"] {
		t.Fatalf("%+v", st)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+"/api/events", nil)
	sse, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sse.Body.Close()
	r := bufio.NewReader(sse.Body)
	r.ReadString('\n') // ": ok"
	r.ReadString('\n')

	post := func(body string) map[string]any {
		req, _ := http.NewRequest("POST", ts.URL+"/api/exec", strings.NewReader(body))
		req.Header.Set("Origin", ts.URL)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		json.NewDecoder(res.Body).Decode(&m)
		return m
	}
	if m := post(`{"net":"twitch","name":"#a","text":"hello"}`); m["error"] == nil {
		t.Fatalf("expected not-connected error, got %v", m)
	}
	var got eventDTO
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if data, ok := strings.CutPrefix(l, "data: "); ok {
			json.Unmarshal([]byte(data), &got)
			if got.Kind == "line" {
				break
			}
		}
	}
	if got.Net != "twitch" || got.Name != "#a" || got.Line == nil || got.Line.Kind != "error" {
		t.Fatalf("%+v", got)
	}

	res, _ = cl.Get(ts.URL + "/api/lines?net=twitch&name=%23a")
	var lines []lineDTO
	json.NewDecoder(res.Body).Decode(&lines)
	res.Body.Close()
	if len(lines) != 1 || !strings.Contains(lines[0].Text, "not connected") {
		t.Fatalf("%+v", lines)
	}

	req2, _ := http.NewRequest("POST", ts.URL+"/api/read", strings.NewReader(`{"net":"twitch","name":"#a"}`))
	req2.Header.Set("Origin", ts.URL)
	res, _ = cl.Do(req2)
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatal(res.StatusCode)
	}
	_ = c
}

func TestListenRefusesNonLoopback(t *testing.T) {
	s, _, _ := setup(t)
	if err := s.ListenAndServe(context.Background(), "0.0.0.0:0", nil); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatal(err)
	}
}
