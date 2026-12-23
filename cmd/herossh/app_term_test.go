package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// appPost calls the running app the way the page does.
func appPost(t *testing.T, url, path, body string) *http.Response {
	t.Helper()
	base, token, _ := strings.Cut(url, "/#")
	req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
	req.Header.Set(appTokenHeader, token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readUntil(t *testing.T, r io.Reader, want string) string {
	t.Helper()
	var got []byte
	buf := make([]byte, 512)
	end := time.Now().Add(5 * time.Second)
	for !strings.Contains(string(got), want) && time.Now().Before(end) {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			break
		}
	}
	if !strings.Contains(string(got), want) {
		t.Fatalf("waiting for %q, got %q", want, got)
	}
	return string(got)
}

func TestAppTerminal(t *testing.T) {
	testHome(t)
	port := testSFTP(t)
	a := newAppAPI()
	url, stop, err := startApp(a, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	id := call(t, a, "saveSession", map[string]any{"name": "srv", "host": "u@127.0.0.1", "port": port})["id"].(string)

	r := call(t, a, "termOpen", map[string]any{"id": id, "cols": 80, "rows": 24})
	if r["needTrust"] == nil {
		t.Fatalf("expected a key question, got %v", r)
	}
	trust := r["needTrust"].(map[string]any)
	call(t, a, "trust", map[string]any{"host": trust["host"], "fingerprint": trust["fingerprint"]})
	if r = call(t, a, "termOpen", map[string]any{"id": id}); r["needAuth"] != true {
		t.Fatalf("expected a password question, got %v", r)
	}
	r = call(t, a, "termOpen", map[string]any{"id": id, "pass": "secret", "cols": 80, "rows": 24})
	key, _ := r["term"].(string)
	if key == "" {
		t.Fatalf("no terminal: %v", r)
	}
	stream := appPost(t, url, "/term/stream?id="+key, "")
	defer stream.Body.Close()
	readUntil(t, stream.Body, "$ ")
	if again := appPost(t, url, "/term/stream?id="+key, ""); again.StatusCode != 404 {
		t.Fatalf("a second reader got %d", again.StatusCode)
	}
	appPost(t, url, "/term/input?id="+key, "hello\r").Body.Close()
	readUntil(t, stream.Body, "ran: hello")
	call(t, a, "termResize", map[string]any{"term": key, "cols": 100, "rows": 30})
	appPost(t, url, "/term/input?id="+key, "exit\r").Body.Close()
	if _, err := io.ReadAll(stream.Body); err != nil {
		t.Fatal(err)
	}
	for i := 0; a.term(key) != nil; i++ {
		if i > 200 {
			t.Fatal("the finished terminal was kept")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// the page's files are served, and nothing else is reachable without the token
	base, _, _ := strings.Cut(url, "/#")
	for path := range appAssets() {
		resp, err := http.Get(base + path)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %v %v", path, resp, err)
		}
		resp.Body.Close()
	}
	for _, path := range []string{"/term/stream", "/term/input", "/ai/chat", "/rpc"} {
		resp, err := http.Post(base+path, "text/plain", nil)
		if err != nil || resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s without token: %v %v", path, resp, err)
		}
		resp.Body.Close()
	}
}

func TestAppHistory(t *testing.T) {
	testHome(t)
	a := newAppAPI()
	for _, c := range []string{"ls -la", "docker ps", "docker ps", " secret thing", "export API_KEY=abc", "mysql -uroot -phunter2",
		"git clone https://me:pw@example.com/x.git", "curl -H 'Authorization: Bearer x' u", "a\nb"} {
		if err := a.historyAdd(c); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(a.historyList(), "|"); got != "docker ps|ls -la" {
		t.Fatalf("history = %q", got)
	}
	data, _ := os.ReadFile(historyPath())
	if strings.Contains(string(data), "docker") {
		t.Fatal("history is stored in plain text")
	}
	if err := a.historyClear(); err != nil || len(a.historyList()) != 0 {
		t.Fatal("history not cleared", err)
	}
}

// fakeAI answers like the two APIs do.
func fakeAI(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claude := r.Header.Get("anthropic-version") != ""
		key := r.Header.Get("Authorization")
		if claude {
			key = r.Header.Get("x-api-key")
		}
		if !strings.Contains(key, "good-key") {
			w.WriteHeader(401)
			io.WriteString(w, `{"error":{"message":"bad key"}}`)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"model-a"},{"id":"model-b"}]}`)
		case "/v1/messages", "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] != "model-a" || body["stream"] != true || body["temperature"] != nil {
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if claude {
				if body["system"] == "" || body["max_tokens"] == nil {
					t.Error("claude request misses fields")
				}
				io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"x\"}}\n\n")
				for _, s := range []string{"Use ", "df.\\n```sh\\ndf -h\\n```\\n"} {
					io.WriteString(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\""+s+"\"}}\n\n")
				}
				io.WriteString(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			} else {
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Use \"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"df.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAppAssistant(t *testing.T) {
	testHome(t)
	srv := fakeAI(t)
	a := newAppAPI()
	ask := func() (string, error) {
		var out strings.Builder
		_, err := a.aiChat(context.Background(), aiChatInput{Messages: []aiEntry{{Role: "user", Content: "disk?"}}},
			func(s string) error { out.WriteString(s); return nil })
		return out.String(), err
	}
	if _, err := ask(); err == nil {
		t.Fatal("asked without a key")
	}
	for _, format := range []string{"openai", "anthropic"} {
		call(t, a, "aiSave", map[string]any{"provider": "custom", "base": srv.URL + "/v1", "format": format, "key": "good-key", "model": "model-a"})
		models, err := a.aiModels("custom")
		if err != nil || len(models) != 2 {
			t.Fatal(format, models, err)
		}
		got, err := ask()
		if err != nil || !strings.HasPrefix(got, "Use df.") {
			t.Fatal(format, got, err)
		}
	}
	seen, _ := json.Marshal(a.aiGet())
	stored, _ := os.ReadFile(aiPath())
	if strings.Contains(string(seen), "good-key") || strings.Contains(string(stored), "good-key") {
		t.Fatal("the key left the program or is stored in plain text")
	}
	// another address must not receive the saved key
	call(t, a, "aiSave", map[string]any{"provider": "custom", "base": "https://other.example/v1", "model": "model-a"})
	if loadAI().Providers["custom"].Key != "" {
		t.Fatal("key moved to another address")
	}
	call(t, a, "aiSave", map[string]any{"provider": "custom", "base": srv.URL + "/v1", "key": "wrong", "model": "model-a"})
	if _, err := ask(); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatal("wrong key:", err)
	}
	for _, bad := range []string{"http://example.com/v1", "ftp://x", "https://u:p@example.com"} {
		if _, err := checkBase(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	// an answer that stops half way is an error, not a short answer
	_, err := readAIStream(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"hal\"}}]}\n"), "openai", func(string) error { return nil })
	if err == nil {
		t.Fatal("a cut stream passed")
	}
}
