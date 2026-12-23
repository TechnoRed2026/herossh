package main

import (
	"archive/zip"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppArchives(t *testing.T) {
	testHome(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "site.zip")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, n := range []string{"css/a.css", `win\b.txt`, "../evil.txt"} {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, "x")
	}
	z.Close()
	f.Close()

	a := newAppAPI()
	defer a.closeAll()
	list := func(p string) map[string]any { return call(t, a, "list", map[string]any{"conn": "local", "path": p}) }
	names := func(m map[string]any) (out string) {
		for _, e := range m["entries"].([]any) {
			out += e.(map[string]any)["name"].(string) + " "
		}
		return out
	}
	top := list(file)
	if top["readonly"] != true || top["parent"] != dir || !strings.Contains(names(top), "css win") {
		t.Fatal(top)
	}
	if sub := list(filepath.Join(file, "css")); names(sub) != "a.css " || sub["parent"] != file {
		t.Fatal(sub)
	}
	for _, change := range []error{
		a.mkdir("local", file, "new"),
		a.rename("local", filepath.Join(file, "css"), "a.css", "b.css"),
		a.remove("local", file, []appItem{{Name: "css", Dir: true}}),
	} {
		if change != errInArchive {
			t.Fatal("changed an archive:", change)
		}
	}
	// leaving closes it, so the file can be moved or deleted
	if list(dir)["readonly"] != false || len(a.archives) != 0 {
		t.Fatal("the archive is still open", a.archives)
	}
	// a real folder with an archive's name is a folder
	odd := filepath.Join(dir, "folder.zip")
	_ = os.Mkdir(odd, 0o755)
	if list(odd)["readonly"] != false {
		t.Fatal("a folder was taken for an archive")
	}

	// an upload that is turned down is still read to the end, or the page would see a failed request
	addr, stop, err := startApp(a, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	u, _ := url.Parse(addr)
	token := u.Fragment
	if token == "" {
		token = u.Query().Get("t")
	}
	req, _ := http.NewRequest("POST", "http://"+u.Host+"/upload?drop=nowhere&name=a&size=8388608", strings.NewReader(strings.Repeat("x", 8<<20)))
	req.Header.Set("X-Herossh-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, _ := io.ReadAll(resp.Body); !strings.Contains(string(b), "that transfer has ended") {
		t.Fatal(resp.Status, string(b))
	}
}
