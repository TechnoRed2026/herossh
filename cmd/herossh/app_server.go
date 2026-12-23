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
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(appHTML)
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
		v, err := a.upload(q.Get("conn"), q.Get("dir"), q.Get("name"), size, q.Get("overwrite") == "1", r.Body)
		reply(w, v, err)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr { // no other name may point a browser at us (DNS rebinding)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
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
