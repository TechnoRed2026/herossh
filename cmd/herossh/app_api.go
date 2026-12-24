package main

// Backend of the graphical manager (herossh gui). The page calls Call(method, args);
// it uses the same store, settings, importers and file systems as the terminal interface.

import (
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type appAPI struct {
	mu sync.Mutex // the store and settings files

	dial    sync.Mutex // connecting uses the global gset
	connMu  sync.Mutex // the maps below
	conns   map[string]*appConn
	jobs    []*appJob
	pending map[string]*untrustedHostKey // host keys waiting for the user's decision
	terms   map[string]*appTerm

	upd   appUpdate
	undos map[string]agentUndoInfo // guarded by connMu
	// files and folders being dropped on the window, guarded by connMu
	drops map[string]*appDrop
	// archives opened in the local side of the file manager, guarded by connMu
	archives map[string]*appArchive
	// how custom models that refuse the usual tools are spoken to: "responses" or "text".
	// toolTag names the blocks of the text way. Both guarded by connMu
	toolWay map[string]string
	toolTag string
	open    func(name string) error // opens a terminal window
}

func newAppAPI() *appAPI {
	interactiveUnlock = false
	noPrompt = true
	return &appAPI{conns: map[string]*appConn{}, pending: map[string]*untrustedHostKey{},
		terms: map[string]*appTerm{}, open: openWindow}
}

var errLocked = errors.New("locked")

// store reads the file again every time, so changes made by the TUI or a session window are never overwritten.
func (a *appAPI) store() (*Store, error) {
	st, err := LoadStore()
	if err == nil {
		return st, nil
	}
	if data, rerr := os.ReadFile(filepath.Join(dataDir(), "sessions.json")); rerr == nil && isVault(data) {
		return nil, errLocked
	}
	return nil, err
}

func (a *appAPI) unlock(pass string) error {
	data, err := os.ReadFile(filepath.Join(dataDir(), "sessions.json"))
	if err != nil {
		return err
	}
	if !isVault(data) || len(data) < len(vaultMagic)+16 {
		return nil
	}
	k := deriveKey(pass, vaultSalt(data))
	if _, err := vaultOpen(k, data); err != nil {
		return err
	}
	return os.Setenv(vaultEnv, hex.EncodeToString(k)) // session windows inherit it
}

type appSession struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Proto     string `json:"proto"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	User      string `json:"user"`
	KeyFile   string `json:"keyFile"`
	UseAgent  bool   `json:"useAgent"`
	ProxyType string `json:"proxyType"`
	ProxyHost string `json:"proxyHost"`
	ProxyPort int    `json:"proxyPort"`
	ProxyUser string `json:"proxyUser"`
	LastUsed  int64  `json:"lastUsed"`
	// secrets never leave the program; the page only learns whether one is saved
	HasPassword  bool `json:"hasPassword"`
	HasKeyPass   bool `json:"hasKeyPass"`
	HasProxyPass bool `json:"hasProxyPass"`
}

func viewSession(s Session) appSession {
	return appSession{ID: s.ID, Name: s.Name, Group: s.Group, Proto: s.Proto, Host: s.Host, Port: s.Port, User: s.User,
		KeyFile: s.KeyFile, UseAgent: s.UseAgent, ProxyType: s.ProxyType, ProxyHost: s.ProxyHost, ProxyPort: s.ProxyPort,
		ProxyUser: s.ProxyUser, LastUsed: s.LastUsed,
		HasPassword: s.Password != "", HasKeyPass: s.KeyPass != "", HasProxyPass: s.ProxyPass != ""}
}

type appSessionInput struct {
	appSession
	Password  string `json:"password"` // empty = keep what is saved
	KeyPass   string `json:"keyPass"`
	ProxyPass string `json:"proxyPass"`
	Forget    bool   `json:"forget"` // remove the saved secrets
}

func (a *appAPI) saveSession(in appSessionInput) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.store()
	if err != nil {
		return "", err
	}
	var s Session
	for _, x := range st.Sessions {
		if in.ID != "" && x.ID == in.ID {
			s = x
		}
	}
	if s.ID == "" {
		s.ID, s.Source = newID(), "manual"
	}
	switch in.Proto {
	case "", "ssh", "sftp":
		s.Proto = ""
	case "ftp", "ftps", "ftps-implicit":
		s.Proto = in.Proto
	default:
		return "", fmt.Errorf("unknown protocol %q", in.Proto)
	}
	switch in.ProxyType {
	case "", "none", "socks4", "socks5", "http", "system":
		s.ProxyType = in.ProxyType
	default:
		return "", fmt.Errorf("unknown proxy type %q", in.ProxyType)
	}
	s.Name, s.Group = strings.TrimSpace(in.Name), strings.TrimSpace(in.Group)
	s.Host, s.User, s.Port = strings.TrimSpace(in.Host), strings.TrimSpace(in.User), in.Port
	s.KeyFile = strings.Trim(strings.TrimSpace(in.KeyFile), `"`)
	s.UseAgent = in.UseAgent
	s.ProxyHost, s.ProxyPort, s.ProxyUser = strings.TrimSpace(in.ProxyHost), in.ProxyPort, strings.TrimSpace(in.ProxyUser)
	if in.Forget {
		s.Password, s.KeyPass, s.ProxyPass = "", "", ""
	}
	if in.Password != "" {
		s.Password = encryptSecret(in.Password)
	}
	if in.KeyPass != "" {
		s.KeyPass = encryptSecret(in.KeyPass)
	}
	if in.ProxyPass != "" {
		s.ProxyPass = encryptSecret(in.ProxyPass)
	}
	if err := finishSession(&s); err != nil {
		return "", err
	}
	st.Upsert(s)
	st.Sort()
	return s.ID, st.Save()
}

// change loads the store, applies f and saves it.
func (a *appAPI) change(f func(st *Store) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.store()
	if err != nil {
		return err
	}
	if err := f(st); err != nil {
		return err
	}
	st.Sort()
	return st.Save()
}

func (a *appAPI) session(id string) (Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.store()
	if err != nil {
		return Session{}, err
	}
	for _, x := range st.Sessions {
		if x.ID == id {
			return x, nil
		}
	}
	return Session{}, errors.New("that session no longer exists")
}

func (a *appAPI) openTerminal(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	st, err := a.store()
	if err != nil {
		return err
	}
	s, ok := st.Find(id)
	if !ok || s.ID != id {
		return errors.New("that session no longer exists")
	}
	ref := s.ID // the name makes a nicer window title, but only if it leads to this session
	if f, ok := st.Find(s.Name); ok && f.ID == s.ID {
		ref = s.Name
	}
	s.LastUsed = time.Now().Unix()
	st.Upsert(s)
	if err := st.Save(); err != nil {
		return err
	}
	return a.open(ref)
}

func (a *appAPI) state() (any, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := LoadSettings()
	type theme struct {
		Name, BG, FG, Cursor, Selection, A1, A2, A3, Green, Yellow, Red string
	}
	var th []theme
	for _, t := range themes {
		th = append(th, theme{t.Name, t.BG, t.FG, t.Cursor, t.Selection, t.A1, t.A2, t.A3, t.Green, t.Yellow, t.Red})
	}
	type source struct{ Name, Desc string }
	var src []source
	for _, s := range importSources {
		src = append(src, source{s.Name, s.Desc})
	}
	hasProxyPass := cfg.GProxyPass != ""
	cfg.GProxyPass = ""
	out := map[string]any{"version": version, "build": build, "settings": cfg, "hasProxyPass": hasProxyPass, "themes": th,
		"importSources": src, "hasDrives": hasDrives, "fonts": installedFonts(), "locked": false, "encrypted": false, "sessions": []appSession{}}
	st, err := a.store()
	if errors.Is(err, errLocked) {
		out["locked"], out["encrypted"] = true, true
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	list := []appSession{}
	for _, s := range st.Sessions {
		list = append(list, viewSession(s))
	}
	out["sessions"], out["encrypted"] = list, st.Encrypted()
	return out, nil
}

func (a *appAPI) saveSettings(raw json.RawMessage) error {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	pass, _ := m["gproxy_password"].(string)
	forget, _ := m["forget_proxy_password"].(bool)
	delete(m, "gproxy_password")
	delete(m, "forget_proxy_password")
	delete(m, "gproxy_pass")
	clean, err := json.Marshal(m)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := LoadSettings()
	if err := json.Unmarshal(clean, &cfg); err != nil {
		return errors.New("a number field has something else in it")
	}
	if forget {
		cfg.GProxyPass = ""
	}
	if pass != "" {
		cfg.GProxyPass = encryptSecret(pass)
	}
	return cfg.Save()
}

func (a *appAPI) setMaster(current, next string) error {
	return a.change(func(st *Store) error {
		if st.Encrypted() && subtle.ConstantTimeCompare(deriveKey(current, st.salt), st.key) != 1 {
			return errWrongPass
		}
		return st.SetPassword(next)
	})
}

func (a *appAPI) runImport(index int, path string) (any, error) {
	if index < 0 || index >= len(importSources) {
		return nil, errors.New("unknown import source")
	}
	found, err := importSources[index].Run(strings.TrimSpace(path))
	if err != nil {
		return nil, err
	}
	added := 0
	err = a.change(func(st *Store) error { added = st.Merge(found); return nil })
	return map[string]int{"found": len(found), "added": added}, err
}

// Call runs one request from the page.
func (a *appAPI) Call(method string, raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	var p struct {
		ID, Pass, Current, Next, Path, Conn, User, Host, Fingerprint, From, To, Name, NewName, Job string
		FromPath, ToPath                                                                           string
		Index, Cols, Rows                                                                          int
		Term, Cmd, Provider, URL, Mode, Undo                                                       string
		Overwrite                                                                                  bool
		Items                                                                                      []appItem
		Total                                                                                      int64
		Files                                                                                      int
		Sub, Failed, Text                                                                          string
		Detail                                                                                     bool
	}
	if method != "saveSession" && method != "saveSettings" {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
	}
	switch method {
	case "state":
		return a.state()
	case "unlock":
		return nil, a.unlock(p.Pass)
	case "lock":
		a.closeAll()
		return nil, os.Unsetenv(vaultEnv)
	case "saveSession":
		var in appSessionInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, errors.New("the port must be a number")
		}
		id, err := a.saveSession(in)
		return map[string]string{"id": id}, err
	case "deleteSession":
		return nil, a.change(func(st *Store) error { st.Delete(p.ID); return nil })
	case "cloneSession":
		return nil, a.change(func(st *Store) error {
			for _, x := range st.Sessions {
				if x.ID == p.ID {
					x.ID, x.Name, x.LastUsed = newID(), x.Name+" copy", 0
					st.Upsert(x)
					return nil
				}
			}
			return errors.New("that session no longer exists")
		})
	case "terminal":
		return nil, a.openTerminal(p.ID)
	case "saveSettings":
		return nil, a.saveSettings(raw)
	case "setMaster":
		return nil, a.setMaster(p.Current, p.Next)
	case "import":
		return a.runImport(p.Index, p.Path)
	case "connect":
		return a.connect(p.ID, p.User, p.Pass)
	case "trust":
		return nil, a.trust(p.Host, p.Fingerprint)
	case "disconnect":
		a.disconnect(p.Conn)
		return nil, nil
	case "list":
		return a.list(p.Conn, p.Path)
	case "mkdir":
		return nil, a.mkdir(p.Conn, p.Path, p.Name)
	case "rename":
		return nil, a.rename(p.Conn, p.Path, p.Name, p.NewName)
	case "remove":
		return nil, a.remove(p.Conn, p.Path, p.Items)
	case "copy":
		return a.copy(p.From, p.FromPath, p.To, p.ToPath, p.Items, p.Overwrite)
	case "termOpen":
		return a.termOpen(p.ID, p.User, p.Pass, p.Cols, p.Rows)
	case "termResize":
		a.termResize(p.Term, p.Cols, p.Rows)
		return nil, nil
	case "termClose":
		a.termClose(p.Term)
		return nil, nil
	case "history":
		return a.historyList(), nil
	case "historyAdd":
		return nil, a.historyAdd(p.Cmd)
	case "historyClear":
		return nil, a.historyClear()
	case "clipboard":
		text, ok := readClipboard()
		return map[string]any{"text": text, "ok": ok}, nil
	case "clipboardSet":
		return map[string]any{"ok": writeClipboard(p.Text)}, nil
	case "openURL":
		if !strings.HasPrefix(p.URL, "http://") && !strings.HasPrefix(p.URL, "https://") {
			return nil, errors.New("only web links can be opened")
		}
		return nil, openURL(p.URL)
	case "updateCheck":
		return a.updateCheck(), nil
	case "updateStart":
		return nil, a.updateStart()
	case "updateStatus":
		return a.updateStatus(), nil
	case "restart":
		return nil, a.restartApp()
	case "releases":
		return appReleases(6), nil
	case "agentGate":
		var in agentStep
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return a.agentGate(in)
	case "agentMode":
		return nil, a.agentMode(p.Mode)
	case "agentFile":
		var in agentFileInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return a.agentFile(in)
	case "agentUndo":
		return nil, a.agentUndoStep(p.Undo)
	case "aiGet":
		return a.aiGet(), nil
	case "aiSave":
		var in aiInput
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return nil, a.aiSave(in)
	case "aiModels":
		return a.aiModels(p.Provider)
	case "monitor":
		return a.monitor(p.Term, p.Detail)
	case "dropCheck":
		if err := checkNames(p.Path); err != nil {
			return nil, err
		}
		ex, err := a.existing(p.Conn, p.Path, p.Items)
		return map[string]any{"exists": ex}, err
	case "dropBegin":
		return a.dropBegin(p.Conn, p.Path, p.Name, p.Total, p.Files)
	case "dropFolder":
		return nil, a.dropFolder(p.ID, p.Sub)
	case "dropEnd":
		a.dropEnd(p.ID, p.Failed)
		return nil, nil
	case "jobs":
		return a.jobList(), nil
	case "cancel":
		a.cancelJob(p.Job)
		return nil, nil
	}
	return nil, fmt.Errorf("unknown method %q", method)
}
