package main

// The graphical manager is one embedded page talking to a server that only listens on this
// computer. Every request needs the random token that the program put into the page's address.

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

//go:embed web/app.html
var appHTML []byte

const appTokenHeader = "X-Herossh-Token"

func appHandler(a *appAPI, addr, token string, quit func()) http.Handler {
	reply := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": v})
	}
	allowed := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPost && subtle.ConstantTimeCompare([]byte(r.Header.Get(appTokenHeader)), []byte(token)) == 1 {
			return true
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self'; connect-src 'self'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(appHTML)
	})
	// the page's own scripts, styles and icon: nothing in them is private
	for path, f := range appAssets() {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", f.mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(f.data)
		})
	}
	mux.HandleFunc("/term/stream", func(w http.ResponseWriter, r *http.Request) {
		if allowed(w, r) {
			a.termStream(w, r, r.URL.Query().Get("id"))
		}
	})
	mux.HandleFunc("/term/input", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err == nil {
			err = a.termInput(r.URL.Query().Get("id"), data)
		}
		reply(w, nil, err)
	})
	mux.HandleFunc("/ai/chat", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		var in aiChatInput
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&in); err != nil {
			reply(w, nil, err)
			return
		}
		// one JSON object per line: {"t": text}, then {"turn": ...} or {"error": why}
		w.Header().Set("Content-Type", "application/x-ndjson")
		enc := json.NewEncoder(w)
		send := func(v any) error {
			if err := enc.Encode(v); err != nil {
				return err
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return nil
		}
		turn, err := a.aiChat(r.Context(), in, func(t string) error { return send(map[string]string{"t": t}) })
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "context canceled") {
				return
			}
			_ = send(map[string]string{"error": msg})
			return
		}
		_ = send(map[string]any{"turn": turn})
	})
	mux.HandleFunc("/rpc", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		var req struct {
			Method string
			Args   json.RawMessage
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			reply(w, nil, err)
			return
		}
		if req.Method == "quit" {
			reply(w, nil, nil)
			quit()
			return
		}
		v, err := a.Call(req.Method, req.Args)
		reply(w, v, err)
	})
	mux.HandleFunc("/upload", func(w http.ResponseWriter, r *http.Request) {
		if !allowed(w, r) {
			return
		}
		q := r.URL.Query()
		size, err := strconv.ParseInt(q.Get("size"), 10, 64)
		if err != nil {
			size = -1
		}
		err = a.dropFile(q.Get("drop"), q.Get("sub"), q.Get("name"), size, r.Body)
		// an answer sent while the page is still sending gets lost: take the rest first
		_, _ = io.Copy(io.Discard, r.Body)
		reply(w, true, err)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr { // no other name may point a browser at us (DNS rebinding)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type appAsset struct {
	mime string
	data []byte
}

//go:embed web/app.css
var appCSS []byte

//go:embed web/app.js
var appJS []byte

//go:embed web/files.js
var filesJS []byte

//go:embed web/settings.js
var settingsJS []byte

//go:embed web/term.js
var termJS []byte

//go:embed web/ai.js
var aiJS []byte

//go:embed web/agent.js
var agentJS []byte

//go:embed web/monitor.js
var monitorJS []byte

//go:embed web/update.js
var updateJS []byte

func appAssets() map[string]appAsset {
	const js, css = "text/javascript; charset=utf-8", "text/css; charset=utf-8"
	m := map[string]appAsset{
		"/app.css": {css, appCSS}, "/app.js": {js, appJS}, "/files.js": {js, filesJS}, "/settings.js": {js, settingsJS},
		"/term.js": {js, termJS}, "/ai.js": {js, aiJS}, "/update.js": {js, updateJS}, "/agent.js": {js, agentJS},
		"/monitor.js": {js, monitorJS},
		"/icon.png":   {"image/png", iconPNG},
		"/xterm.css":  {css, []byte(xtermCSS)}, "/xterm.js": {js, []byte(xtermJS)},
	}
	for name, src := range map[string]string{"fit": fitJS, "webgl": webglJS, "unicode11": uni11JS, "web-links": linksJS, "search": searchJS} {
		m["/addon-"+name+".js"] = appAsset{js, []byte(src)}
	}
	return m
}

// startApp starts the server and returns the address to open.
func startApp(a *appAPI, quit func()) (url string, stop func(), err error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		l.Close()
		return "", nil, err
	}
	token := hex.EncodeToString(b)
	addr := l.Addr().String()
	srv := &http.Server{Handler: appHandler(a, addr, token, quit)}
	go func() { _ = srv.Serve(l) }()
	return "http://" + addr + "/#" + token, func() { _ = srv.Close(); a.closeAll() }, nil
}
