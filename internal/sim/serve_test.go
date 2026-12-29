package sim

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"agentdeck/internal/engine"
)

const (
	testHost  = "127.0.0.1:47000"
	testToken = "00000000aaaabbbbccccddddeeeeffff"
)

type scriptFunc func(action string, session int) error

func (f scriptFunc) Do(action string, session int) error { return f(action, session) }

func ask(h http.Handler, method, path, body string, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testHost+path, strings.NewReader(body))
	if method == http.MethodPost {
		r.Header.Set("Origin", "http://"+testHost)
		r.Header.Set("Content-Type", "application/json")
	}
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestOnlyThePageItselfGetsIn(t *testing.T) {
	v := New(Options{})
	h := newHandler(t.Context(), testHost, testToken, v, Page{})
	root := "/" + testToken + "/"
	press := `{"control":"c2","kind":"down"}`
	tests := []struct {
		name         string
		method, path string
		change       func(*http.Request)
		want         int
	}{
		{"page", "GET", root, nil, 200},
		{"style", "GET", root + "style.css", nil, 200},
		{"code", "GET", root + "app.js", nil, 200},
		{"icon", "GET", root + "icon.svg", nil, 200},
		{"no slash", "GET", "/" + testToken, nil, 302},
		{"press", "POST", root + "input", nil, 200},
		{"no token", "GET", "/", nil, 404},
		{"no token, a file", "GET", "/app.js", nil, 404},
		{"wrong token", "GET", "/" + strings.Repeat("0", 32) + "/", nil, 404},
		{"start of the token", "GET", root[:20] + "/", nil, 404},
		{"wrong token, press", "POST", "/input", nil, 404},
		{"other files", "GET", root + "web/app.js", nil, 404},
		{"way out", "GET", root + "../serve.go", nil, 307}, // to an address without the token
		{"press by link", "GET", root + "input", nil, 405},
		{"other host", "GET", root, func(r *http.Request) { r.Host = "pad.example:47000" }, 403},
		{"localhost", "GET", root, func(r *http.Request) { r.Host = "localhost:47000" }, 403},
		{"other port", "GET", root, func(r *http.Request) { r.Host = "127.0.0.1:47001" }, 403},
		{"read from another page", "GET", root + "events", func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }, 403},
		{"press from another page", "POST", root + "input", func(r *http.Request) { r.Header.Set("Origin", "http://example.com") }, 403},
		{"press from a file", "POST", root + "input", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"press without origin", "POST", root + "input", func(r *http.Request) { r.Header.Del("Origin") }, 403},
		{"press from a form", "POST", root + "input", func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, 415},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := ""
			if tt.method == http.MethodPost {
				body = press
			}
			w := ask(h, tt.method, tt.path, body, tt.change)
			if w.Code != tt.want {
				t.Errorf("status %d, want %d", w.Code, tt.want)
			}
			policy := w.Header().Get("Content-Security-Policy")
			if !strings.HasPrefix(policy, "default-src 'none';") || strings.Contains(policy, "unsafe") {
				t.Errorf("content security policy = %q", policy)
			}
			if w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("headers = %v", w.Header())
			}
		})
	}
}

func TestPageMovesTheControls(t *testing.T) {
	v := New(Options{})
	h := newHandler(t.Context(), testHost, testToken, v, Page{})
	send := func(body string) int { return ask(h, "POST", "/"+testToken+"/input", body, nil).Code }

	if code := send(`{"control":"c2","kind":"down"}`); code != 200 || !slices.Equal(v.Snapshot().Pressed, []engine.Control{"c2"}) {
		t.Errorf("down: status %d, pressed %v", code, v.Snapshot().Pressed)
	}
	if code := send(`{"control":"c2","kind":"up"}`); code != 200 || len(v.Snapshot().Pressed) != 0 {
		t.Errorf("up: status %d, pressed %v", code, v.Snapshot().Pressed)
	}
	if code := send(`{"control":"kl","kind":"turn","steps":2}`); code != 200 {
		t.Errorf("turn: status %d", code)
	}
	for body, want := range map[string]int{
		`{"control":"c9","kind":"down"}`:   422,
		`{"control":"kl","kind":"turn"}`:   422,
		`{"control":"c2","kind":"hover"}`:  422,
		`{"control":`:                      400,
		`[]`:                               400,
		`"` + strings.Repeat("x", maxBody): 400,
	} {
		if code := send(body); code != want {
			t.Errorf("%.40s: status %d, want %d", body, code, want)
		}
	}
}

func TestPageRunsTheScript(t *testing.T) {
	var did []string
	page := Page{Script: scriptFunc(func(action string, session int) error {
		did = append(did, action)
		if session == 2 {
			return errors.New("Start this session first.")
		}
		return nil
	})}
	h := newHandler(t.Context(), testHost, testToken, New(Options{}), page)
	send := func(h http.Handler, body string) *httptest.ResponseRecorder {
		return ask(h, "POST", "/"+testToken+"/script", body, nil)
	}
	if w := send(h, `{"action":"ask","session":1}`); w.Code != 200 {
		t.Errorf("status %d", w.Code)
	}
	if w := send(h, `{"action":"ask","session":2}`); w.Code != 422 || !strings.Contains(w.Body.String(), "Start this session first.") {
		t.Errorf("status %d, body %s", w.Code, w.Body)
	}
	for _, body := range []string{`{"action":"rm","session":1}`, `{"action":"ask","session":0}`, `{"action":"ask","session":7}`} {
		if w := send(h, body); w.Code != 422 {
			t.Errorf("%s: status %d", body, w.Code)
		}
	}
	if !slices.Equal(did, []string{"ask", "ask"}) {
		t.Errorf("the script did %v", did)
	}
	if w := send(newHandler(t.Context(), testHost, testToken, New(Options{}), Page{}), `{"action":"ask","session":1}`); w.Code != 422 {
		t.Errorf("without a script: status %d", w.Code)
	}
}

func TestPageHasEveryControlAndAction(t *testing.T) {
	html, err := web.ReadFile("web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range Controls {
		if strings.Count(string(html), `data-control="`+string(c)+`"`) != 1 {
			t.Errorf("control %s is not on the page once", c)
		}
	}
	for _, c := range []string{"kl", "kr"} {
		if !strings.Contains(string(html), `data-turn="`+c+`"`) {
			t.Errorf("turn %s is not on the page", c)
		}
	}
	for action := range actions {
		if !strings.Contains(string(html), `data-action="`+action+`"`) {
			t.Errorf("action %s is not on the page", action)
		}
	}
	for _, text := range []string{"This is a simulation.", "can approve a real request"} {
		if !strings.Contains(string(html), text) {
			t.Errorf("the page does not say %q", text)
		}
	}
	for _, bad := range []string{"style=\"", "<script>", "onclick", "http://", "https://"} {
		if strings.Contains(string(html), bad) {
			t.Errorf("the page contains %q, which its policy blocks", bad)
		}
	}
}

func TestServePage(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	shown := make(chan string, 10)
	view := request("7be1", "go test ./...\nrm \u202e")
	url, err := ServePage(ctx, New(Options{Screen: true}), Page{
		View:   func() engine.View { return view },
		Shown:  func(tag string) { shown <- tag },
		Labels: map[engine.Control]string{"c1": "Think", "zz": "Nothing"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") || len(url) < len("http://127.0.0.1:1/")+32 {
		t.Fatalf("url = %s", url)
	}

	response, err := http.Get(url + "events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	lines := bufio.NewScanner(response.Body)
	next := func(event string, into any) {
		t.Helper()
		for lines.Scan() {
			if lines.Text() != "event: "+event {
				continue
			}
			lines.Scan()
			if err := json.Unmarshal([]byte(strings.TrimPrefix(lines.Text(), "data: ")), into); err != nil {
				t.Fatal(err)
			}
			return
		}
		t.Fatalf("no %s event: %v", event, lines.Err())
	}
	var setup setupState
	next("setup", &setup)
	if setup.Labels["c1"] != "Think" || setup.Labels["c2"] != "Approve" || len(setup.Labels) != 6 || setup.Script {
		t.Errorf("setup = %+v", setup)
	}
	var state pageState
	next("state", &state)
	if state.Connected || len(state.Lights) != engine.Keys || state.Lights[0].Text != "empty" || len(state.Screen) != screenRows {
		t.Errorf("state = %+v", state)
	}
	want := requestState{Tag: "7be1", Tool: "Bash", Summary: "go test", Detail: "go test ./...\nrm \\u202e", Left: "1:29", Queued: 1}
	if state.Card == nil || state.Card.Tool != "Codex" || state.Card.Computer != "laptop" || *state.Card.Request != want {
		t.Errorf("card = %+v, request = %+v", state.Card, state.Card.Request)
	}

	post, err := http.NewRequest("POST", url+"shown", strings.NewReader(`{"tag":"7be1"}`))
	if err != nil {
		t.Fatal(err)
	}
	post.Header.Set("Content-Type", "application/json")
	post.Header.Set("Origin", url[:strings.LastIndex(url[:len(url)-1], "/")])
	answer, err := http.DefaultClient.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	answer.Body.Close()
	if got := <-shown; got != "7be1" {
		t.Errorf("shown = %q", got)
	}

	cancel()
	io.Copy(io.Discard, response.Body)
	select {
	case got := <-shown:
		if got != "" {
			t.Errorf("shown after the page closed = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody was told that the page closed")
	}
	if _, err := http.Get(url); err == nil {
		t.Error("the page is still served")
	}
}

func TestCardText(t *testing.T) {
	now := time.Now()
	s := request("", "").Showing
	s.State = engine.StateScreen
	s.Session.Ref.Machine = ""
	if c := card(s, now); c.Request != nil || c.Computer != "this computer" || c.Text != "answer at the computer" {
		t.Errorf("card = %+v", c)
	}
	for left, want := range map[time.Duration]string{-time.Second: "0:00", 59900 * time.Millisecond: "0:59", 9 * time.Minute: "9:00"} {
		if got := timeLeft(left); got != want {
			t.Errorf("timeLeft(%v) = %q, want %q", left, got, want)
		}
	}
	if got, want := visible("caf\u00e9\t\u200b\u00a0\x1b\n\U000e0041"), `café\x09\u200b\xa0\x1b`+"\n"+`\U000e0041`; got != want {
		t.Errorf("visible = %q, want %q", got, want)
	}
}
