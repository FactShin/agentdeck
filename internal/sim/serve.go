package sim

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"agentdeck/internal/engine"
)

//go:embed web
var web embed.FS

// Actions the page asks a Script for. Each is about one fake session.
const (
	ActionStart      = "start"       // a Claude Code session appears
	ActionStartCodex = "start_codex" // a Codex session appears
	ActionWork       = "work"
	ActionAsk        = "ask"      // a permission request the pad can answer
	ActionQuestion   = "question" // something that needs an answer at the computer
	ActionFinish     = "finish"
	ActionFail       = "fail"
	ActionEnd        = "end"
)

var actions = map[string]bool{
	ActionStart: true, ActionStartCodex: true, ActionWork: true, ActionAsk: true,
	ActionQuestion: true, ActionFinish: true, ActionFail: true, ActionEnd: true,
}

// Sessions is how many fake sessions the page can run. They count from 1 and
// have nothing to do with the number of the key they get.
const Sessions = 6

// Script plays the fake sessions. The page shows the error text to the user.
type Script interface {
	Do(action string, session int) error
}

// Page connects the web page to the rest of the simulator. The functions are
// called from several goroutines. Script and Shown may be nil.
type Page struct {
	// View returns what the pop-up card would show.
	View func() engine.View
	// Shown is called with the tag of the request the page's card is showing,
	// and with an empty tag when it shows none or nobody has the page open.
	Shown  func(tag string)
	Script Script
	// Labels name the controls c1 to c6. Missing ones get the name of what
	// they do with the default settings.
	Labels map[engine.Control]string
}

const (
	lookEvery  = 40 * time.Millisecond // how often the page is checked for changes
	writeLimit = 5 * time.Second
	maxBody    = 1 << 10
)

// ServePage shows the pad on a web page until ctx ends. Only a browser on this
// computer can open it, and only with the returned address, which holds a
// random token.
func ServePage(ctx context.Context, v *VirtualPad, p Page) (url string, err error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("could not open the simulator page: %w", err)
	}
	var secret [16]byte
	rand.Read(secret[:]) // never fails, it would end the program instead
	token := hex.EncodeToString(secret[:])
	host := listener.Addr().String()

	server := &http.Server{
		Handler:           newHandler(ctx, host, token, v, p),
		ReadHeaderTimeout: writeLimit, // a limit on all reading would also end /events
		MaxHeaderBytes:    16 << 10,
	}
	context.AfterFunc(ctx, func() { server.Close() })
	go server.Serve(listener)
	return "http://" + host + "/" + token + "/", nil
}

type handler struct {
	ctx     context.Context
	pad     *VirtualPad
	page    Page
	viewers atomic.Int32
}

func newHandler(ctx context.Context, host, token string, v *VirtualPad, p Page) http.Handler {
	h := &handler{ctx: ctx, pad: v, page: p}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", file("index.html", "text/html; charset=utf-8"))
	mux.HandleFunc("GET /style.css", file("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /app.js", file("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /icon.svg", file("icon.svg", "image/svg+xml"))
	mux.HandleFunc("GET /events", h.events)
	mux.HandleFunc("POST /input", h.input)
	mux.HandleFunc("POST /script", h.script)
	mux.HandleFunc("POST /shown", h.shown)
	return guard(host, token, mux)
}

// guard lets only the page itself through. The host check stops a web site that
// points its own name at this computer, the origin check stops other pages.
func guard(host, token string, next http.Handler) http.Handler {
	origin := "http://" + host
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		head := w.Header()
		head.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; "+
			"connect-src 'self'; img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		head.Set("X-Content-Type-Options", "nosniff")
		head.Set("Referrer-Policy", "no-referrer")
		head.Set("Cross-Origin-Opener-Policy", "same-origin")
		head.Set("Cross-Origin-Resource-Policy", "same-origin")
		head.Set("Cache-Control", "no-store")

		from := r.Header.Get("Origin")
		switch {
		case r.Host != host,
			from != "" && from != origin,
			from == "" && r.Method != http.MethodGet && r.Method != http.MethodHead:
			http.Error(w, "Open the exact address that agentdeck printed.", http.StatusForbidden)
			return
		}
		given, path, slash := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if subtle.ConstantTimeCompare([]byte(given), []byte(token)) != 1 {
			http.Error(w, "Not found. Open the exact address that agentdeck printed.", http.StatusNotFound)
			return
		}
		if !slash {
			http.Redirect(w, r, "/"+token+"/", http.StatusFound)
			return
		}
		inner := r.Clone(r.Context())
		inner.URL.Path, inner.URL.RawPath = "/"+path, ""
		next.ServeHTTP(w, inner)
	})
}

func file(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		data, err := web.ReadFile("web/" + name)
		if err != nil {
			http.Error(w, "This page is missing from the program.", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Write(data)
	}
}

// events streams the state of the pad and the card, whenever it changes.
func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	h.viewers.Add(1)
	defer func() {
		if h.viewers.Add(-1) == 0 {
			h.reportShown("")
		}
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	out := http.NewResponseController(w)
	send := func(name string, data []byte) error {
		out.SetWriteDeadline(time.Now().Add(writeLimit))
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data); err != nil {
			return err
		}
		return out.Flush()
	}

	setup, err := json.Marshal(h.setup())
	if err != nil || send("setup", setup) != nil {
		return
	}
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for last := ""; ; {
		state, err := json.Marshal(h.state(time.Now()))
		if err != nil {
			return
		}
		if string(state) != last {
			if send("state", state) != nil {
				return
			}
			last = string(state)
		}
		select {
		case <-tick.C:
		case <-r.Context().Done():
			return
		case <-h.ctx.Done():
			return
		}
	}
}

// input is a control moved on the page.
func (h *handler) input(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Control engine.Control   `json:"control"`
		Kind    engine.InputKind `json:"kind"`
		Steps   int              `json:"steps"`
	}
	if !read(w, r, &in) {
		return
	}
	var err error
	switch in.Kind {
	case engine.Down:
		err = h.pad.Press(in.Control)
	case engine.Up:
		err = h.pad.Release(in.Control)
	case engine.Turn:
		err = h.pad.Turn(in.Control, in.Steps)
	default:
		err = fmt.Errorf("unknown input %q", in.Kind)
	}
	reply(w, err)
}

// script starts a fake session or makes one do something.
func (h *handler) script(w http.ResponseWriter, r *http.Request) {
	var do struct {
		Action  string `json:"action"`
		Session int    `json:"session"`
	}
	if !read(w, r, &do) {
		return
	}
	switch {
	case h.page.Script == nil:
		reply(w, errors.New("this simulator has no fake sessions"))
	case !actions[do.Action] || do.Session < 1 || do.Session > Sessions:
		reply(w, fmt.Errorf("unknown action %q for session %d", do.Action, do.Session))
	default:
		reply(w, h.page.Script.Do(do.Action, do.Session))
	}
}

// shown is the page saying which request its card shows.
func (h *handler) shown(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tag string `json:"tag"`
	}
	if !read(w, r, &in) {
		return
	}
	h.reportShown(in.Tag)
	reply(w, nil)
}

func (h *handler) reportShown(tag string) {
	if h.page.Shown != nil {
		h.page.Shown(tag)
	}
}

func read(w http.ResponseWriter, r *http.Request, into any) bool {
	if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || kind != "application/json" {
		http.Error(w, "Send JSON.", http.StatusUnsupportedMediaType)
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(into); err != nil {
		http.Error(w, "This is not a valid message.", http.StatusBadRequest)
		return false
	}
	return true
}

func reply(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err == nil {
		w.Write([]byte("{}\n"))
		return
	}
	w.WriteHeader(http.StatusUnprocessableEntity)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
