package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// MCP server (stdio, JSON-RPC 2.0): `herossh --mcp`.
// Tools: list_sessions, run_command (needs mcp_allow_exec in settings).

type rpcReq struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

func runMCP() error {
	set := LoadSettings()
	if !set.MCPEnabled {
		return fmt.Errorf("MCP server is disabled: enable it in HeroSSH settings (s -> MCP server)")
	}
	gset = set
	gset.HostKeyPolicy = "strict" // never prompt on stdin
	out := os.Stdout
	os.Stdout = os.Stderr // stray prints must not corrupt the protocol

	interactiveUnlock = false
	st, err := LoadStore()
	if err != nil {
		return err
	}
	var mu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		mu.Lock()
		out.Write(append(b, '\n'))
		mu.Unlock()
	}
	reply := func(id json.RawMessage, res any) { send(map[string]any{"jsonrpc": "2.0", "id": id, "result": res}) }
	fail := func(id json.RawMessage, code int, msg string) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
	}
	text := func(s string, isErr bool) map[string]any {
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}, "isError": isErr}
	}

	tools := []any{
		map[string]any{"name": "list_sessions", "description": "List saved HeroSSH sessions (no secrets).",
			"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
		map[string]any{"name": "run_command", "description": "Run a shell command on a saved session over SSH and return stdout/stderr and exit code.",
			"inputSchema": map[string]any{"type": "object", "required": []string{"session", "command"}, "properties": map[string]any{
				"session": map[string]any{"type": "string", "description": "session name or host"},
				"command": map[string]any{"type": "string"}}}},
	}

	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var r rpcReq
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		isNote := len(r.ID) == 0
		switch r.Method {
		case "initialize":
			reply(r.ID, map[string]any{"protocolVersion": "2024-11-05",
				"capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo":   map[string]any{"name": "herossh", "version": version}})
		case "tools/list":
			reply(r.ID, map[string]any{"tools": tools})
		case "tools/call":
			var p struct {
				Name string `json:"name"`
				Args struct {
					Session string `json:"session"`
					Command string `json:"command"`
				} `json:"arguments"`
			}
			_ = json.Unmarshal(r.Params, &p)
			switch p.Name {
			case "list_sessions":
				var sb strings.Builder
				for _, s := range st.Sessions {
					fmt.Fprintf(&sb, "%s\t%s@%s:%d\t%s\n", s.Name, s.User, s.Host, max(s.Port, 22), s.Group)
				}
				reply(r.ID, text(sb.String(), false))
			case "run_command":
				if !gset.MCPAllowExec {
					reply(r.ID, text("run_command is disabled (settings -> MCP server -> Allow commands)", true))
					break
				}
				var sess *Session
				for i := range st.Sessions {
					if strings.EqualFold(st.Sessions[i].Name, p.Args.Session) || strings.EqualFold(st.Sessions[i].Host, p.Args.Session) {
						sess = &st.Sessions[i]
						break
					}
				}
				if sess == nil {
					reply(r.ID, text("no such session: "+p.Args.Session, true))
					break
				}
				go func(id json.RawMessage, s Session, cmd string) {
					o, err := mcpExec(&s, cmd)
					if err != nil {
						reply(id, text(o+"\nerror: "+err.Error(), true))
						return
					}
					reply(id, text(o, false))
				}(r.ID, *sess, p.Args.Command)
			default:
				fail(r.ID, -32602, "unknown tool")
			}
		case "ping":
			reply(r.ID, map[string]any{})
		default:
			if !isNote {
				fail(r.ID, -32601, "method not found")
			}
		}
	}
	return sc.Err()
}

func mcpExec(s *Session, cmd string) (string, error) {
	port := s.Port
	if port == 0 {
		port = gset.DefaultPort
	}
	user := s.User
	if user == "" {
		user = gset.DefaultUser
	}
	if user == "" {
		return "", fmt.Errorf("no username for session")
	}
	target := net.JoinHostPort(s.Host, strconv.Itoa(port))
	auths, cleanup := buildAuth(s, user)
	defer cleanup()
	cfg := &ssh.ClientConfig{User: user, Auth: auths, HostKeyCallback: checkHostKey,
		Timeout: time.Duration(gset.ConnectTimeout) * time.Second}
	conn, err := dialVia(resolveProxy(s), target)
	if err != nil {
		return "", err
	}
	_ = conn.SetDeadline(time.Now().Add(time.Duration(gset.MCPTimeout+gset.ConnectTimeout) * time.Second))
	c, chans, reqs, err := ssh.NewClientConn(conn, target, cfg)
	if err != nil {
		conn.Close()
		return "", err
	}
	client := ssh.NewClient(c, chans, reqs)
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	var buf bytes.Buffer
	sess.Stdout, sess.Stderr = &buf, &buf
	err = sess.Run(cmd)
	o := buf.String()
	if len(o) > 200000 {
		o = o[:200000] + "\n...truncated"
	}
	if ee, ok := err.(*ssh.ExitError); ok {
		return fmt.Sprintf("%s\n[exit %d]", o, ee.ExitStatus()), nil
	}
	return o, err
}
