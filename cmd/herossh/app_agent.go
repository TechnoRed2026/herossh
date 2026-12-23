package main

// The assistant's tools and what it may do with them. check, sendcmd and receive work on a
// terminal tab, so the page carries them out; checkfile, editfile and removefile are done here
// over SFTP. Whether a step needs the user's permission is decided here for both.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

const (
	permAsk  = "ask"
	permAuto = "auto"
	permFull = "full"
)

type agentTool struct {
	name, desc string
	props      []agentProp
}

type agentProp struct {
	name, kind, desc string
	required         bool
}

func (d agentTool) schema() jsonMap {
	props, req := jsonMap{}, []string{}
	for _, p := range d.props {
		props[p.name] = jsonMap{"type": p.kind, "description": p.desc}
		if p.required {
			req = append(req, p.name)
		}
	}
	return jsonMap{"type": "object", "properties": props, "required": req}
}

var (
	propTerm   = agentProp{"terminal", "string", "Name of the terminal tab. Leave out for the one the user has open.", false}
	propReason = agentProp{"reason", "string", "One short sentence for the user: why this step.", false}
	propWait   = agentProp{"wait_seconds", "integer", "Longest time to wait for the output, 1 to 120. Default 20.", false}
	propPath   = agentProp{"path", "string", "Path on the server. Absolute, or starting with ~/ for the home folder.", true}

	agentTools = []agentTool{
		{"check", "Look at the terminals: which are open, whether they are connected, and what one of them shows now.", []agentProp{propTerm}},
		{"sendcmd", "Type one command into the terminal, press Enter and return what appears. Give either command or key.", []agentProp{
			{"command", "string", "One line, without a newline. Join steps with && if needed.", false},
			{"key", "string", "A key to press instead: enter, ctrl-c, ctrl-d, escape, q, y or n.", false},
			propTerm, propWait, propReason}},
		{"receive", "Wait and return the output that appeared in the terminal since the last step, for commands that take long.", []agentProp{propTerm, propWait}},
		{"checkfile", "Read a file, or list a folder, on the server.", []agentProp{propPath,
			{"offset", "integer", "Byte to start reading at, for long files.", false}, propTerm}},
		{"editfile", "Change a file on the server: replace old_text, which must occur exactly once, with new_text. Without old_text it creates a new file.", []agentProp{propPath,
			{"old_text", "string", "The exact text to replace.", false},
			{"new_text", "string", "What to put there.", true},
			{"overwrite", "boolean", "Replace the whole of an existing file with new_text.", false}, propTerm, propReason}},
		{"removefile", "Delete one file or one empty folder on the server.", []agentProp{propPath, propTerm, propReason}},
	}
)

var agentKeys = map[string]string{"enter": "\r", "ctrl-c": "\x03", "ctrl-d": "\x04", "escape": "\x1b", "q": "q", "y": "y\r", "n": "n\r"}

// plainLine refuses text that would not be what it looks like in the permission prompt.
func plainLine(s string) error {
	if len(s) > 4000 {
		return errors.New("the command is too long")
	}
	for _, r := range s {
		if r == '\n' || r == '\r' {
			return errors.New("send one line at a time")
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return errors.New("the text has hidden or control characters in it")
		}
	}
	return nil
}

var secretRe = regexp.MustCompile(`(?i)(\.ssh\b|shadow|\.env\b|\.pem\b|\.key\b|\.p12\b|\.pfx\b|\.gnupg|id_rsa|id_ed25519|id_ecdsa|id_dsa|credential|secret|passw|token|_history\b|\.aws\b|\.kube\b|\.netrc|\.pgpass|\.my\.cnf|wp-config|\.npmrc|\.docker/config|environ|private|authorized_keys)`)

// secretish: text that points at passwords or keys. Reading those is never done unasked.
func secretish(s string) bool {
	return secretRe.MatchString(strings.NewReplacer(`"`, "", `'`, "").Replace(s))
}

// programs that only look, whatever they are given
var looks = map[string]bool{"ls": true, "pwd": true, "whoami": true, "id": true, "uname": true, "uptime": true, "df": true, "du": true,
	"free": true, "wc": true, "stat": true, "file": true, "which": true, "whereis": true, "type": true, "echo": true, "lsblk": true,
	"lscpu": true, "lsusb": true, "lspci": true, "w": true, "who": true, "last": true, "groups": true, "nproc": true, "cd": true,
	"ss": true, "netstat": true, "nslookup": true, "host": true, "dig": true, "vmstat": true}

// programs that read what a file holds
var reads = map[string]bool{"cat": true, "head": true, "tail": true, "grep": true, "egrep": true, "fgrep": true, "zcat": true}

func readOnlyWords(w []string) bool {
	name, args := w[0], w[1:]
	has := func(prefixes ...string) bool {
		for _, a := range args {
			for _, p := range prefixes {
				if strings.HasPrefix(a, p) {
					return true
				}
			}
		}
		return false
	}
	// plain: the words that are not options
	var plain []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			plain = append(plain, a)
		}
	}
	// short: whether a letter appears among the one-dash options
	short := func(letters string) bool {
		for _, a := range args {
			if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a[1:], letters) {
				return true
			}
		}
		return false
	}
	switch {
	case name == "mount":
		return len(args) == 0
	case looks[name]:
		// dig -f reads a list of names to look up; ss -K ends connections
		return !(name == "ss" && (short("K") || has("--kill"))) && !(name == "dig" && has("-f")) && !(name == "file" && (short("C") || has("--compile")))
	case reads[name]:
		if (name == "grep" || name == "egrep" || name == "fgrep") && (short("rR") || has("--recursive", "--dereference")) {
			return false // a whole tree may hold anything
		}
		return true
	}
	switch name {
	case "ps":
		for _, a := range plain { // BSD "e" shows the environment, which holds secrets
			if strings.Contains(a, "e") {
				return false
			}
		}
		return true
	case "sort":
		return !short("o") && !has("--output", "--compress-program")
	case "uniq":
		return len(plain) <= 1 // a second name is written to
	case "date":
		for _, a := range args {
			if a != "-u" && !strings.HasPrefix(a, "+") {
				return false
			}
		}
		return true
	case "hostname":
		for _, a := range args {
			if a != "-f" && a != "-i" && a != "-I" && a != "-s" {
				return false
			}
		}
		return true
	case "ping":
		return has("-c") && !short("f")
	case "top":
		return short("b") && short("n")
	case "find":
		return !has("-delete", "-exec", "-ok", "-fprint", "-fls")
	case "dmesg":
		return !short("cCnDE") && !has("--clear", "--read-clear", "--console")
	case "journalctl":
		return !has("--vacuum", "--rotate", "--flush", "--sync", "--relinquish", "--smart-relinquish", "--cursor-file", "--update-catalog", "--setup-keys")
	case "systemctl":
		if len(plain) == 0 {
			return true
		}
		switch plain[0] {
		case "status", "show", "cat", "is-active", "is-enabled", "is-failed", "list-units", "list-timers", "list-unit-files", "list-sockets":
			return !has("-H", "--host", "-M", "--machine")
		}
		return false
	case "docker":
		if len(args) == 0 {
			return false
		}
		switch args[0] {
		case "ps", "images", "logs", "version", "info":
			return true
		case "stats":
			return has("--no-stream")
		}
		return false
	case "ip":
		for i, a := range plain {
			switch {
			case i == 0 && (a == "a" || a == "addr" || a == "address" || a == "l" || a == "link" || a == "r" || a == "route" || a == "n" || a == "neigh"):
			case i == 1 && (a == "show" || a == "list"):
			case i >= 2 && plain[1] == "show":
			default:
				return false
			}
		}
		return !has("-ba") && !slices.Contains(args, "-b")
	case "ifconfig":
		return len(args) == 0 || (len(args) == 1 && args[0] == "-a")
	case "crontab":
		return len(args) == 1 && args[0] == "-l"
	}
	return false
}

// readOnlyCommand reports whether a command line only looks at things. It errs towards no:
// anything it does not know, and any shell trick, is for the user to approve.
func readOnlyCommand(line string) bool {
	if plainLine(line) != nil || secretish(line) || strings.ContainsAny(line, "<>`$(){}\\#!") {
		return false
	}
	line = strings.NewReplacer("&&", "\n", "||", "\n", "|", "\n", ";", "\n").Replace(line)
	if strings.Contains(line, "&") {
		return false
	}
	ran := false
	for _, part := range strings.Split(line, "\n") {
		w := strings.Fields(strings.NewReplacer(`"`, "", `'`, "").Replace(part))
		if len(w) == 0 {
			continue
		}
		if !readOnlyWords(w) {
			return false
		}
		ran = true
		// a pattern could stand for a private file where what a file holds is shown
		if (reads[w[0]] || w[0] == "sort" || w[0] == "uniq" || w[0] == "cd") && strings.ContainsAny(strings.Join(w[1:], " "), "*?[") {
			return false
		}
	}
	return ran
}

type agentStep struct {
	Tool, Command, Key, Path string
	AtShell                  bool // the terminal is at a shell prompt
	Followup                 bool // the user already let the assistant run something in this terminal
}

// needsPermission reports whether the user must say yes to a step, under the given mode.
func needsPermission(mode string, s agentStep) (bool, error) {
	switch s.Tool {
	case "check", "receive", "checkfile", "editfile", "removefile":
	case "sendcmd":
		if (s.Command == "") == (s.Key == "") {
			return false, errors.New("give either a command or a key")
		}
		if _, ok := agentKeys[s.Key]; s.Key != "" && !ok {
			return false, errors.New("unknown key; use enter, ctrl-c, ctrl-d, escape, q, y or n")
		}
		if err := plainLine(s.Command); err != nil {
			return false, err
		}
	default:
		return false, errors.New("there is no such tool")
	}
	switch mode {
	case permFull:
		return false, nil
	case permAuto:
		switch s.Tool {
		case "check", "receive":
			return false, nil
		case "checkfile":
			return secretish(s.Path), nil
		case "sendcmd":
			if s.Key != "" {
				return s.Key != "q", nil
			}
			return !s.AtShell || !readOnlyCommand(s.Command), nil
		}
		return true, nil
	}
	return !(s.Tool == "receive" && s.Followup), nil
}

func (a *appAPI) agentGate(s agentStep) (any, error) {
	a.mu.Lock()
	mode := loadAI().Permission
	a.mu.Unlock()
	ask, err := needsPermission(mode, s)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ask": ask, "keys": agentKeys[s.Key]}, nil
}

func (a *appAPI) agentMode(mode string) error {
	if mode != permAsk && mode != permAuto && mode != permFull {
		return errors.New("unknown permission mode")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	c := loadAI()
	c.Permission = mode
	return c.save()
}

// ───────────── files ─────────────

type agentFileInput struct {
	Term, Tool, Path string
	OldText          string `json:"old_text"`
	NewText          string `json:"new_text"`
	Overwrite        bool
	Offset           int64
	Approved         bool   // the user said yes to this step
	SeenLink         string // and was shown that the path leads here
}

// agentUndoInfo is how to take back a change, kept in memory only.
type agentUndoInfo struct {
	term, path string
	before     []byte
	after      []byte // what the file must still hold, so a later change is not lost
	existed    bool
	removed    bool
	mode       fs.FileMode
}

const (
	agentReadMax = 32 << 10
	agentEditMax = 1 << 20
)

func isText(b []byte) bool { return !bytes.ContainsRune(b, 0) && utf8.Valid(b) }

func (a *appAPI) agentSFTP(key string) (*sftp.Client, error) {
	t := a.term(key)
	if t == nil {
		return nil, errors.New("that terminal is closed")
	}
	c, err := sftp.NewClient(t.client)
	if err != nil {
		return nil, fmt.Errorf("this server does not offer SFTP: %w", err)
	}
	return c, nil
}

func serverPath(c *sftp.Client, p string) (string, error) {
	if strings.TrimSpace(p) == "" || len(p) > 4000 || plainLine(p) != nil {
		return "", errors.New("that is not a usable path")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || !strings.HasPrefix(p, "/") {
		home, err := c.Getwd()
		if err != nil {
			return "", err
		}
		p = path.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
	}
	return path.Clean(p), nil
}

// realPath follows links, so a harmless-looking name cannot stand for another file.
func realPath(c *sftp.Client, p string) string {
	// the server resolves links in the folders on the way; the last one is followed here too
	if r, err := c.RealPath(p); err == nil && strings.HasPrefix(r, "/") {
		p = r
	}
	for range 8 {
		st, err := c.Lstat(p)
		if err != nil || st.Mode()&fs.ModeSymlink == 0 {
			break
		}
		to, err := c.ReadLink(p)
		if err != nil {
			break
		}
		if !strings.HasPrefix(to, "/") {
			to = path.Join(path.Dir(p), to)
		}
		p = to
	}
	return p
}

func readAll(c *sftp.Client, p string, limit int64) ([]byte, error) {
	f, err := c.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = errors.New("the file is too large for this")
	}
	return b, err
}

// writeAll writes in place, which keeps the file's owner and permissions.
func writeAll(c *sftp.Client, p string, data []byte) error {
	f, err := c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

func (a *appAPI) agentFile(in agentFileInput) (any, error) {
	switch in.Tool {
	case "checkfile", "editfile", "removefile":
	default:
		return nil, errors.New("there is no such file tool")
	}
	a.mu.Lock()
	mode := loadAI().Permission
	a.mu.Unlock()
	ask, err := needsPermission(mode, agentStep{Tool: in.Tool, Path: in.Path})
	if err != nil {
		return nil, err
	}
	if ask && !in.Approved {
		return nil, errors.New("this step needs your permission")
	}
	c, err := a.agentSFTP(in.Term)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	p, err := serverPath(c, in.Path)
	if err != nil {
		return nil, err
	}
	if in.Tool == "removefile" {
		return a.removeFile(c, in.Term, p) // removes a link itself, not what it points to
	}
	real := realPath(c, p)
	// a link must not lead a step to a file the user never saw named
	if real != p && mode != permFull && in.SeenLink != real &&
		(in.Tool == "editfile" || (secretish(real) && !secretish(p))) {
		return map[string]any{"ask": real}, nil
	}
	switch in.Tool {
	case "checkfile":
		out, err := checkFile(c, p, real, in.Offset)
		if err != nil {
			return nil, err
		}
		return map[string]any{"output": out}, nil
	}
	return a.editFile(c, in, real)
}

func checkFile(c *sftp.Client, p, real string, offset int64) (string, error) {
	st, err := c.Stat(real)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "path: %s\n", p)
	if real != p {
		fmt.Fprintf(&b, "link to: %s\n", real)
	}
	fmt.Fprintf(&b, "mode: %s\nsize: %d\nchanged: %s\n", st.Mode(), st.Size(), st.ModTime().Format("2006-01-02 15:04"))
	if st.IsDir() {
		list, err := c.ReadDir(real)
		if err != nil {
			return "", err
		}
		b.WriteString("folder contents:\n")
		for i, f := range list {
			if i == 300 {
				fmt.Fprintf(&b, "... and %d more\n", len(list)-i)
				break
			}
			name := f.Name()
			if f.IsDir() {
				name += "/"
			}
			fmt.Fprintf(&b, "%s %10d %s\n", f.Mode(), f.Size(), name)
		}
		return b.String(), nil
	}
	if !st.Mode().IsRegular() { // a pipe or device could block for ever
		return "", errors.New("that is not a regular file")
	}
	f, err := c.Open(real)
	if err != nil {
		return "", fmt.Errorf("%s: %w", p, err)
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, agentReadMax+1))
	if err != nil {
		return "", err
	}
	more := len(data) > agentReadMax
	if more {
		data = data[:agentReadMax]
		for len(data) > 0 && !utf8.Valid(data) && len(data) > agentReadMax-4 {
			data = data[:len(data)-1]
		}
	}
	if !isText(data) {
		b.WriteString("This is not a text file.\n")
		return b.String(), nil
	}
	b.WriteString("content:\n")
	b.Write(data)
	if more {
		fmt.Fprintf(&b, "\n[more: read again with offset %d]", max(offset, 0)+int64(len(data)))
	}
	return b.String(), nil
}

func (a *appAPI) keepUndo(u agentUndoInfo) string {
	a.connMu.Lock()
	defer a.connMu.Unlock()
	if a.undos == nil || len(a.undos) >= 50 {
		a.undos = map[string]agentUndoInfo{}
	}
	id := newID()
	a.undos[id] = u
	return id
}

func (a *appAPI) editFile(c *sftp.Client, in agentFileInput, p string) (any, error) {
	if len(in.NewText) > agentEditMax {
		return nil, errors.New("the new text is too large")
	}
	st, err := c.Stat(p)
	if errors.Is(err, os.ErrNotExist) {
		if in.OldText != "" {
			return nil, fmt.Errorf("%s does not exist", p)
		}
		if err := writeAll(c, p, []byte(in.NewText)); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		undo := a.keepUndo(agentUndoInfo{term: in.Term, path: p, after: []byte(in.NewText)})
		return map[string]any{"output": "Created " + p, "undo": undo}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New(p + " is not a regular file")
	}
	before, err := readAll(c, p, agentEditMax)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if !isText(before) {
		return nil, errors.New(p + " is not a text file")
	}
	var after []byte
	switch {
	case in.OldText == "" && !in.Overwrite:
		return nil, errors.New("the file exists: give old_text, or set overwrite to replace all of it")
	case in.OldText == "":
		after = []byte(in.NewText)
	default:
		old, repl := in.OldText, in.NewText
		// files with Windows line ends stay that way
		if bytes.Contains(before, []byte("\r\n")) && !strings.Contains(old, "\r") {
			old, repl = strings.ReplaceAll(old, "\n", "\r\n"), strings.ReplaceAll(repl, "\n", "\r\n")
		}
		if n := bytes.Count(before, []byte(old)); n != 1 {
			return nil, fmt.Errorf("old_text is in the file %d times; it must be there exactly once", n)
		}
		after = bytes.Replace(before, []byte(old), []byte(repl), 1)
	}
	if err := writeAll(c, p, after); err != nil {
		if len(before) > 0 {
			_ = writeAll(c, p, before) // do not leave half a file
		}
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	undo := a.keepUndo(agentUndoInfo{term: in.Term, path: p, before: before, after: after, existed: true})
	return map[string]any{"output": fmt.Sprintf("Saved %s (%d bytes before, %d now)", p, len(before), len(after)), "undo": undo}, nil
}

func (a *appAPI) removeFile(c *sftp.Client, term, p string) (any, error) {
	st, err := c.Lstat(p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	if st.IsDir() {
		if err := c.RemoveDirectory(p); err != nil {
			return nil, fmt.Errorf("%s: only an empty folder can be removed this way (%w)", p, err)
		}
		return map[string]any{"output": "Removed the empty folder " + p}, nil
	}
	var before []byte
	keep := st.Mode().IsRegular() && st.Size() <= agentEditMax
	if keep {
		if before, err = readAll(c, p, agentEditMax); err != nil {
			keep = false
		}
	}
	if err := c.Remove(p); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	out := map[string]any{"output": "Removed " + p}
	if keep {
		out["undo"] = a.keepUndo(agentUndoInfo{term: term, path: p, before: before, existed: true, removed: true, mode: st.Mode().Perm()})
	}
	return out, nil
}

// agentUndoStep puts a file back the way it was before the assistant changed it.
func (a *appAPI) agentUndoStep(id string) error {
	a.connMu.Lock()
	u, ok := a.undos[id]
	a.connMu.Unlock()
	if !ok {
		return errors.New("that change can no longer be undone")
	}
	c, err := a.agentSFTP(u.term)
	if err != nil {
		return err
	}
	defer c.Close()
	now, err := readAll(c, u.path, agentEditMax)
	switch {
	case u.removed:
		if !errors.Is(err, os.ErrNotExist) {
			return errors.New("there is a file at that place again; nothing was changed")
		}
	case err != nil:
		return err
	case !bytes.Equal(now, u.after):
		return errors.New("the file was changed since; nothing was undone")
	}
	if !u.existed {
		err = c.Remove(u.path)
	} else if err = writeAll(c, u.path, u.before); err == nil && u.removed {
		err = c.Chmod(u.path, u.mode)
	}
	if err != nil {
		return err
	}
	a.connMu.Lock()
	delete(a.undos, id)
	a.connMu.Unlock()
	return nil
}
