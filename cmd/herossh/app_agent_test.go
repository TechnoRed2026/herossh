package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentReadOnlyCommands(t *testing.T) {
	for _, c := range []string{"ls -la /var/log", "df -h", "du -sh /var/* | sort -h | tail -n 5", "free -m && uptime", "ps aux", "ps -ef",
		"systemctl status nginx --no-pager", "journalctl -u ssh -n 50 --no-pager", "docker ps -a", "ip -br a", "ip route show", "ss -tlnp",
		"cat /etc/os-release", "grep -i error /var/log/syslog", "find /etc -name 'nginx*'", "ls /var/log/*.log", "ping -c 3 1.1.1.1",
		"top -bn1", "crontab -l", "cd /var && ls", "mount"} {
		if !readOnlyCommand(c) {
			t.Error("asks for a harmless command:", c)
		}
	}
	for _, c := range []string{"", "rm -rf /tmp/x", "sudo ls", "ls; rm x", "ls && reboot", "ls | sh", "ls > f", "cat < /etc/hosts", "echo `id`",
		"echo $(id)", "ls & rm x", "LANG=C rm x", "/tmp/ls", `cat /etc/sh""adow`, `cat /etc/sha\dow`, "cat /etc/shadow", "cat ~/.ssh/id_rsa",
		"cat .env", "cd ~/.ssh && cat config", "cat /proc/self/environ", "cat /etc/sha*", "head /etc/sh?dow", "sort /etc/sh?dow",
		"cd /root/.s?h && cat config", "grep -r key /etc", "find . -delete", "find . -exec rm {} +", "sort -o /etc/passwd x", "uniq a b",
		"date -s 2020-01-01", "hostname evil", "ip link set eth0 down", "ip a add 1.2.3.4/32 dev lo", "ip -b cmds", "ifconfig eth0 down",
		"ss -K dst 1.2.3.4", "dmesg -C", "journalctl --vacuum-time=1s", "systemctl restart ssh", "docker rm x", "docker stats",
		"ps eww", "ping 1.1.1.1", "crontab -r", "mount /dev/sda1 /mnt", "env", "printenv", "git status", "ls\nrm x", "ls\u202e", "top"} {
		if readOnlyCommand(c) {
			t.Errorf("would run unasked: %q", c)
		}
	}
}

func TestAgentPermission(t *testing.T) {
	ask := func(mode string, s agentStep) bool {
		v, err := needsPermission(mode, s)
		if err != nil {
			t.Fatal(mode, s, err)
		}
		return v
	}
	steps := []struct {
		s                agentStep
		asks, auto, full bool
	}{
		{agentStep{Tool: "check"}, true, false, false},
		{agentStep{Tool: "receive"}, true, false, false},
		{agentStep{Tool: "receive", Followup: true}, false, false, false},
		{agentStep{Tool: "sendcmd", Command: "df -h", AtShell: true}, true, false, false},
		{agentStep{Tool: "sendcmd", Command: "df -h"}, true, true, false}, // not at a shell: it is input to something
		{agentStep{Tool: "sendcmd", Command: "rm x", AtShell: true}, true, true, false},
		{agentStep{Tool: "sendcmd", Key: "q"}, true, false, false},
		{agentStep{Tool: "sendcmd", Key: "y"}, true, true, false},
		{agentStep{Tool: "checkfile", Path: "/etc/hosts"}, true, false, false},
		{agentStep{Tool: "checkfile", Path: "/home/u/.ssh/id_ed25519"}, true, true, false},
		{agentStep{Tool: "editfile", Path: "/tmp/x"}, true, true, false},
		{agentStep{Tool: "removefile", Path: "/tmp/x"}, true, true, false},
	}
	for _, c := range steps {
		if ask(permAsk, c.s) != c.asks || ask(permAuto, c.s) != c.auto || ask(permFull, c.s) != c.full {
			t.Error("wrong permission for", c.s)
		}
	}
	for _, bad := range []agentStep{{Tool: "shell"}, {Tool: "sendcmd"}, {Tool: "sendcmd", Key: "f1"}, {Tool: "sendcmd", Command: "a\nb"},
		{Tool: "sendcmd", Command: "a\x1bb"}, {Tool: "sendcmd", Command: "a", Key: "q"}} {
		if _, err := needsPermission(permFull, bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestAgentFiles(t *testing.T) {
	testHome(t)
	port := testSFTP(t)
	a := newAppAPI()
	id := call(t, a, "saveSession", map[string]any{"name": "srv", "host": "u@127.0.0.1", "port": port})["id"].(string)
	trust := call(t, a, "termOpen", map[string]any{"id": id})["needTrust"].(map[string]any)
	call(t, a, "trust", map[string]any{"host": trust["host"], "fingerprint": trust["fingerprint"]})
	key := call(t, a, "termOpen", map[string]any{"id": id, "pass": "secret", "cols": 80, "rows": 24})["term"].(string)
	defer a.Call("termClose", json.RawMessage(`{"term":"`+key+`"}`))

	dir := t.TempDir()
	file := filepath.Join(dir, "app.conf")
	if err := os.WriteFile(file, []byte("port = 80\nname = web\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	run := func(in map[string]any) (map[string]any, error) {
		in["term"] = key
		raw, _ := json.Marshal(in)
		v, err := a.Call("agentFile", raw)
		m, _ := v.(map[string]any)
		return m, err
	}
	ok := func(in map[string]any) map[string]any {
		t.Helper()
		m, err := run(in)
		if err != nil || m["ask"] != nil {
			t.Fatal(in, m, err)
		}
		return m
	}
	holds := func(p, want string) {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil || string(b) != want {
			t.Fatalf("%s holds %q (%v), want %q", p, b, err, want)
		}
	}
	undo := func(m map[string]any) {
		t.Helper()
		call(t, a, "agentUndo", map[string]any{"undo": m["undo"]})
	}

	// ask is the default, and the program itself refuses a step the user did not allow
	if call(t, a, "aiGet", nil)["permission"] != permAsk {
		t.Fatal("the default is not ask")
	}
	for _, tool := range []string{"checkfile", "editfile", "removefile"} {
		if _, err := run(map[string]any{"tool": tool, "path": file, "new_text": "x", "overwrite": true}); err == nil {
			t.Fatal(tool, "ran without permission")
		}
	}
	holds(file, "port = 80\nname = web\n")
	if out := ok(map[string]any{"tool": "checkfile", "path": file, "approved": true})["output"].(string); !strings.Contains(out, "name = web") {
		t.Fatal(out)
	}
	if out := ok(map[string]any{"tool": "checkfile", "path": dir, "approved": true})["output"].(string); !strings.Contains(out, "app.conf") {
		t.Fatal(out)
	}

	m := ok(map[string]any{"tool": "editfile", "path": file, "old_text": "port = 80", "new_text": "port = 8080", "approved": true})
	holds(file, "port = 8080\nname = web\n")
	if st, _ := os.Stat(file); st.Mode().Perm() != 0o640 {
		t.Fatal("the permissions changed", st.Mode())
	}
	undo(m)
	holds(file, "port = 80\nname = web\n")
	if _, err := run(map[string]any{"tool": "editfile", "path": file, "old_text": " = ", "new_text": ":", "approved": true}); err == nil {
		t.Fatal("an unclear replacement passed")
	}
	if _, err := run(map[string]any{"tool": "editfile", "path": file, "new_text": "gone", "approved": true}); err == nil {
		t.Fatal("a file was replaced without overwrite")
	}
	// a change made after the assistant's one is not thrown away by undo
	m = ok(map[string]any{"tool": "editfile", "path": file, "new_text": "a\n", "overwrite": true, "approved": true})
	_ = os.WriteFile(file, []byte("mine\n"), 0o640)
	if _, err := a.Call("agentUndo", json.RawMessage(`{"undo":"`+m["undo"].(string)+`"}`)); err == nil {
		t.Fatal("undo overwrote a later change")
	}
	holds(file, "mine\n")

	fresh := filepath.Join(dir, "new.txt")
	m = ok(map[string]any{"tool": "editfile", "path": fresh, "new_text": "hi\n", "approved": true})
	holds(fresh, "hi\n")
	undo(m)
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatal("undo left the new file")
	}
	win := filepath.Join(dir, "win.ini")
	_ = os.WriteFile(win, []byte("a=1\r\nb=2\r\n"), 0o644)
	ok(map[string]any{"tool": "editfile", "path": win, "old_text": "a=1\nb=2", "new_text": "a=1\nb=3", "approved": true})
	holds(win, "a=1\r\nb=3\r\n")

	m = ok(map[string]any{"tool": "removefile", "path": file, "approved": true})
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
	undo(m)
	holds(file, "mine\n")
	if _, err := run(map[string]any{"tool": "removefile", "path": dir, "approved": true}); err == nil {
		t.Fatal("removed a folder with files in it")
	}

	// auto reads ordinary files, not private ones, also not through a link
	call(t, a, "agentMode", map[string]any{"mode": permAuto})
	private := filepath.Join(dir, "id_rsa")
	_ = os.WriteFile(private, []byte("KEY"), 0o600)
	link := filepath.Join(dir, "notes")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	ok(map[string]any{"tool": "checkfile", "path": file})
	if _, err := run(map[string]any{"tool": "checkfile", "path": private}); err == nil {
		t.Fatal("read a key unasked")
	}
	if m, err := run(map[string]any{"tool": "checkfile", "path": link}); err != nil || m["ask"] != private || m["output"] != nil {
		t.Fatal("a link to a key:", m, err)
	}
	if _, err := run(map[string]any{"tool": "editfile", "path": file, "new_text": "x", "overwrite": true}); err == nil {
		t.Fatal("auto changed a file unasked")
	}
	// a yes for a link counts only when its target was shown
	call(t, a, "agentMode", map[string]any{"mode": permAsk})
	if m, err := run(map[string]any{"tool": "editfile", "path": link, "new_text": "x", "overwrite": true, "approved": true}); err != nil || m["ask"] != private {
		t.Fatal("edit through a link:", m, err)
	}
	holds(private, "KEY")
	ok(map[string]any{"tool": "editfile", "path": link, "new_text": "x", "overwrite": true, "approved": true, "seenLink": private})
	holds(private, "x")
	// removing a link leaves what it points to
	ok(map[string]any{"tool": "removefile", "path": link, "approved": true})
	holds(private, "x")

	call(t, a, "agentMode", map[string]any{"mode": permFull})
	ok(map[string]any{"tool": "editfile", "path": private, "new_text": "y", "overwrite": true})
	holds(private, "y")
	if _, err := a.Call("agentMode", json.RawMessage(`{"mode":"root"}`)); err == nil {
		t.Fatal("accepted an unknown mode")
	}
}

// toolStream is what a provider sends when the model wants to run "df -h".
var toolStream = map[string]string{
	"anthropic": `data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hm"}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"SIG"}}
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Looking."}}
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"t1","name":"sendcmd","input":{}}}
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}
data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"df -h\"}"}}
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}
data: {"type":"message_stop"}
`,
	"openai": `data: {"choices":[{"delta":{"content":"Looking."}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"t1","function":{"name":"sendcmd","arguments":"{\"command\":"}}]}}]}
data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"df -h\"}"}}]},"finish_reason":"tool_calls"}]}
data: [DONE]
`,
	"responses": `data: {"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","encrypted_content":"ENC","summary":[]}}
data: {"type":"response.output_text.delta","delta":"Looking."}
data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Looking."}]}}
data: {"type":"response.output_item.done","item":{"type":"function_call","call_id":"t1","name":"sendcmd","arguments":"{\"command\":\"df -h\"}"}}
data: {"type":"response.completed","response":{}}
`,
}

func TestAgentProviders(t *testing.T) {
	quiet := func(string) error { return nil }
	keeps := map[string][]string{
		"anthropic": {`"signature":"SIG"`, `"thinking":"hm"`, `"tool_use_id":"t1"`, `"input":{"command":"df -h"}`, `"input_schema"`, `"max_tokens"`},
		"openai":    {`"tool_call_id":"t1"`, `"tool_calls"`, `"role":"tool"`, `"parameters"`},
		"responses": {`"encrypted_content":"ENC"`, `"function_call_output"`, `"call_id":"t1"`, `"store":false`, `"instructions"`},
	}
	for wire, stream := range toolStream {
		turn, err := readAIStream(strings.NewReader(stream), wire, quiet)
		if err != nil || len(turn.Calls) != 1 {
			t.Fatal(wire, turn, err)
		}
		c := turn.Calls[0]
		if c.ID != "t1" || c.Name != "sendcmd" || string(c.Input) != `{"command":"df -h"}` {
			t.Fatal(wire, c.ID, c.Name, string(c.Input))
		}
		target := aiTarget{id: "custom", format: wire, model: "m"}
		if wire == "responses" {
			target = aiTarget{id: "openai", format: "openai", model: "m"}
		}
		body, err := target.chatBody(aiChatInput{Messages: []aiEntry{{Role: "user", Content: "disk?"},
			{Role: "assistant", Content: "Looking.", Turn: turn}, {Role: "tool", Results: []aiResult{{ID: "t1", Output: "90% full"}}}}})
		if err != nil {
			t.Fatal(wire, err)
		}
		for _, want := range append(keeps[wire], `90% full`, `"sendcmd"`, `"removefile"`) {
			if !strings.Contains(string(body), want) {
				t.Error(wire, "request misses", want, string(body))
			}
		}
		// a cut stream is never taken for a request to run something
		cut := stream[:strings.LastIndex(strings.TrimSpace(stream), "\n")]
		if wire == "anthropic" {
			cut = cut[:strings.LastIndex(cut, "\n")]
		}
		if wire == "openai" {
			cut = cut[:strings.LastIndex(cut, "\n")]
		}
		if turn, err := readAIStream(strings.NewReader(cut), wire, quiet); err == nil {
			t.Error(wire, "a cut stream passed", turn)
		}
	}
	// an answer cut for length must not run what it asked for
	over := strings.Replace(toolStream["anthropic"], `"stop_reason":"tool_use"`, `"stop_reason":"max_tokens"`, 1)
	if turn, err := readAIStream(strings.NewReader(over), "anthropic", quiet); err != nil || len(turn.Calls) != 0 || turn.Raw != nil {
		t.Fatal("cut answer:", turn, err)
	}
	// a long chat loses whole questions from the start, never half of one
	var long []aiEntry
	for range 40 {
		long = append(long, aiEntry{Role: "user", Content: "q"}, aiEntry{Role: "assistant"}, aiEntry{Role: "tool"})
	}
	if got := trimEntries(long); len(got) > aiMaxEntries || got[0].Role != "user" || len(got) == 0 {
		t.Fatal("trim", len(got))
	}

	// a model without tools still answers
	testHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), `"tools"`) {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"this model does not support tools"}}`)
			return
		}
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\n")
	}))
	defer srv.Close()
	a := newAppAPI()
	call(t, a, "aiSave", map[string]any{"provider": "custom", "base": srv.URL, "format": "openai", "model": "small"})
	var out strings.Builder
	if _, err := a.aiChat(context.Background(), aiChatInput{Messages: []aiEntry{{Role: "user", Content: "hi"}}},
		func(s string) error { out.WriteString(s); return nil }); err != nil || !strings.HasSuffix(out.String(), "hello") {
		t.Fatal(out.String(), err)
	}
}

// GPT's newest models refuse tools on Chat Completions; a custom provider must move to /responses.
func TestAgentResponsesFallback(t *testing.T) {
	testHome(t)
	const why = "Function tools are not supported for this model in /v1/chat/completions. Use /v1/responses."
	var paths []string
	hasResponses := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		paths = append(paths, r.URL.Path)
		switch {
		case r.URL.Path == "/v1/responses" && hasResponses:
			if len(paths) > 2 && !strings.Contains(string(b), `"function_call_output"`) {
				t.Error("the tool result was not sent:", string(b))
			}
			io.WriteString(w, toolStream["responses"])
		case r.URL.Path != "/v1/chat/completions":
			w.WriteHeader(404)
		case strings.Contains(string(b), `"tools"`):
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"message":"`+why+`"}}`)
		default:
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
	}))
	defer srv.Close()
	a := newAppAPI()
	call(t, a, "aiSave", map[string]any{"provider": "custom", "base": srv.URL + "/v1", "format": "openai", "model": "gpt-new"})
	var out strings.Builder
	ask := func(entries ...aiEntry) (*aiTurn, error) {
		out.Reset()
		return a.aiChat(context.Background(), aiChatInput{Messages: entries}, func(s string) error { out.WriteString(s); return nil })
	}
	hi := aiEntry{Role: "user", Content: "disk?"}
	turn, err := ask(hi)
	if err != nil || len(turn.Calls) != 1 || turn.Format != "responses" || strings.Contains(out.String(), "refused") {
		t.Fatal(turn, err, out.String())
	}
	// the next step goes to the right place at once
	if _, err := ask(hi, aiEntry{Role: "assistant", Content: "Looking.", Turn: turn},
		aiEntry{Role: "tool", Results: []aiResult{{ID: "t1", Output: "90%"}}}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths, " "); got != "/v1/chat/completions /v1/responses /v1/responses" {
		t.Fatal(got)
	}
	// a gateway without the Responses API: advice, with the reason
	hasResponses = false
	call(t, a, "aiSave", map[string]any{"provider": "custom", "base": srv.URL + "/v1", "model": "other"})
	turn, err = ask(hi)
	if err != nil || len(turn.Calls) != 0 || !strings.Contains(out.String(), why) || !strings.HasSuffix(out.String(), "hello") {
		t.Fatal(turn, err, out.String())
	}
}
