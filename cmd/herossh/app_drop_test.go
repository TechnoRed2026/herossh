package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A dropped folder arrives as folders and files of one transfer.
func TestAppDrop(t *testing.T) {
	testHome(t)
	port := testSFTP(t)
	a := newAppAPI()
	defer a.closeAll()
	remote := t.TempDir()
	id0 := call(t, a, "saveSession", map[string]any{"name": "srv", "host": "127.0.0.1", "port": port, "user": "u", "password": "secret"})["id"].(string)
	trust := call(t, a, "connect", map[string]any{"id": id0})["needTrust"]
	call(t, a, "trust", trust)
	conn := call(t, a, "connect", map[string]any{"id": id0})["conn"].(string)

	_ = os.MkdirAll(filepath.Join(remote, "site"), 0o755)
	_ = os.WriteFile(filepath.Join(remote, "site", "index.html"), []byte("old"), 0o644)
	ex := call(t, a, "dropCheck", map[string]any{"conn": conn, "path": remote, "items": []map[string]any{{"name": "site"}, {"name": "new"}}})
	if got, _ := ex["exists"].([]any); len(got) != 1 || got[0] != "site" {
		t.Fatalf("exists: %v", ex)
	}

	d := call(t, a, "dropBegin", map[string]any{"conn": conn, "path": remote, "name": "site", "total": 9, "files": 2})
	id := d["drop"].(string)
	call(t, a, "dropFolder", map[string]any{"id": id, "sub": "site/empty"})
	if err := a.dropFile(id, "site", "index.html", 3, bytes.NewReader([]byte("new"))); err != nil {
		t.Fatal(err)
	}
	if err := a.dropFile(id, "site/css/deep", "a.css", 6, bytes.NewReader([]byte("body{}"))); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"..", "x"}, {"site/../..", "x"}, {"/etc", "x"}, {"site", ".."}, {"site", "a/b"}} {
		if err := a.dropFile(id, bad[0], bad[1], 1, bytes.NewReader([]byte("x"))); err == nil {
			t.Fatalf("%q must be refused", bad)
		}
	}
	if err := a.dropFile(id, "", "short", 10, bytes.NewReader([]byte("x"))); err == nil {
		t.Fatal("a cut upload must be reported")
	}
	call(t, a, "dropEnd", map[string]any{"id": id})

	for p, want := range map[string]string{"site/index.html": "new", "site/css/deep/a.css": "body{}"} {
		if b, _ := os.ReadFile(filepath.Join(remote, filepath.FromSlash(p))); string(b) != want {
			t.Fatalf("%s: %q", p, b)
		}
	}
	if s, err := os.Stat(filepath.Join(remote, "site", "empty")); err != nil || !s.IsDir() {
		t.Fatal("empty folder missing")
	}
	if err := a.dropFile(id, "", "late", 0, bytes.NewReader(nil)); err == nil {
		t.Fatal("an ended drop takes nothing more")
	}

	// cancelling in the tray stops the rest
	d = call(t, a, "dropBegin", map[string]any{"conn": conn, "path": remote, "name": "c", "total": 1, "files": 1})
	call(t, a, "cancel", map[string]any{"job": d["job"]})
	raw, _ := json.Marshal(map[string]any{"id": d["drop"], "sub": "c"})
	if _, err := a.Call("dropFolder", raw); err == nil {
		t.Fatal("cancelled drop went on")
	}
	call(t, a, "dropEnd", map[string]any{"id": d["drop"], "failed": "cancelled"})
	if j := a.jobList(); !j[len(j)-1].Done || j[len(j)-1].Error != "cancelled" {
		t.Fatalf("jobs: %+v", j)
	}
}
