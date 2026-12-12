package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func TestArchiveKind(t *testing.T) {
	for name, want := range map[string]string{
		"a.zip": "zip", "A.ZIP": "zip", "lib.jar": "zip",
		"x.tar": "tar", "x.tar.gz": "tar", "x.TGZ": "tar", "x.tar.bz2": "tar",
		"x.rar": "ext", "x.7z": "ext", "x.tar.xz": "ext",
		"x.txt": "", "zip": "", "x.docx": "",
	} {
		if got := archiveKind(name); got != want {
			t.Errorf("archiveKind(%q) = %q, want %q", name, got, want)
		}
	}
}

func names(l []FileEntry) string {
	var n []string
	for _, e := range l {
		s := e.Name
		if e.Dir {
			s += "/"
		}
		n = append(n, s)
	}
	sort.Strings(n)
	return strings.Join(n, ",")
}

func TestZipFS(t *testing.T) {
	dir := t.TempDir()
	zp := filepath.Join(dir, "t.zip")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	add("a.txt", "AAA")
	add("dir/b.txt", "BBBB")
	add(`dir\c.txt`, "C") // made on Windows
	add("../evil.txt", "E")
	add("deep/er/f.txt", "F")
	add("empty/", "")
	zw.Close()
	if err := os.WriteFile(zp, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	z, err := openZipFS(zp)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if !isReadOnly(z) {
		t.Error("zipFS must be read-only")
	}
	root, _ := z.List("/")
	if got, want := names(root), "a.txt,deep/,dir/,empty/,evil.txt"; got != want {
		t.Errorf("root = %s, want %s", got, want)
	}
	if l, _ := z.List("/dir"); names(l) != "b.txt,c.txt" {
		t.Errorf("/dir = %s", names(l))
	}
	if l, _ := z.List("/deep"); names(l) != "er/" {
		t.Errorf("/deep = %s", names(l))
	}
	r, size, err := z.Open("/dir/b.txt")
	if err != nil || size != 4 {
		t.Fatalf("open: %v size %d", err, size)
	}
	b, _ := io.ReadAll(r)
	r.Close()
	if string(b) != "BBBB" {
		t.Errorf("content %q", b)
	}
	if _, _, err := z.Open("/nope"); err == nil {
		t.Error("missing file must fail")
	}
	if _, err := z.List("/nope"); err == nil {
		t.Error("missing dir must fail")
	}
	if z.Mkdir("/x") == nil || z.Remove("/a.txt", false) == nil || z.Rename("/a", "/b") == nil {
		t.Error("write operations must fail")
	}
	if _, err := z.Create("/x"); err == nil {
		t.Error("create must fail")
	}
}

func makeTarGz(t *testing.T, path string) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	file := func(name, body string) {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		io.WriteString(tw, body)
	}
	tw.WriteHeader(&tar.Header{Name: "top/", Mode: 0o755, Typeflag: tar.TypeDir})
	file("top/one.txt", "1")
	file("top/sub/two.txt", "22")
	file("../../escape.txt", "x")
	file("/abs.txt", "y")
	tw.WriteHeader(&tar.Header{Name: "top/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	tw.Close()
	gz.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExtractTarSafe(t *testing.T) {
	root := t.TempDir()
	arch := filepath.Join(root, "a.tar.gz")
	makeTarGz(t, arch)
	dest := filepath.Join(root, "out")
	os.Mkdir(dest, 0o755)
	if err := extractTar(arch, dest); err != nil {
		t.Fatal(err)
	}
	var got []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && p != arch {
			rel, _ := filepath.Rel(root, p)
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(got)
	want := "out/abs.txt,out/escape.txt,out/top/one.txt,out/top/sub/two.txt"
	if strings.Join(got, ",") != want {
		t.Errorf("files = %v, want %s", got, want)
	}
	if _, err := os.Lstat(filepath.Join(dest, "top", "link")); err == nil {
		t.Error("symlink entries must be skipped")
	}
	if _, err := os.Stat(filepath.Join(root, "escape.txt")); err == nil {
		t.Error("an entry escaped the destination")
	}
}

func TestOpenArchiveTar(t *testing.T) {
	root := t.TempDir()
	arch := filepath.Join(root, "a.tgz")
	makeTarGz(t, arch)
	res, err := openArchive(arch)
	if err != nil {
		t.Fatal(err)
	}
	defer removeTemp(res.tmp)
	if res.tmp == "" || res.root != res.tmp {
		t.Fatalf("bad result %+v", res)
	}
	l, err := res.fs.List(res.fs.Join(res.root, "top"))
	if err != nil || names(l) != "one.txt,sub/" {
		t.Errorf("list: %v %v", names(l), err)
	}
	removeTemp(res.tmp)
	if _, err := os.Stat(res.tmp); err == nil {
		t.Error("temp folder not removed")
	}
}

func TestExtractExternal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the fake 7z")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in -o*) d=\"${a#-o}\";; esac; done\necho \"$@\" > \"$d/args.txt\"\n"
	if err := os.WriteFile(filepath.Join(bin, "7z"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	dest := t.TempDir()
	if err := extractExternal("/some/where/x.7z", dest); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "args.txt"))
	if err != nil || !strings.Contains(string(b), "x -y -bd -o"+dest+" /some/where/x.7z") {
		t.Errorf("args %q err %v", b, err)
	}

	t.Setenv("PATH", t.TempDir()) // nothing installed
	if err := extractExternal("/some/where/x.rar", dest); err == nil || !strings.Contains(err.Error(), "no extractor") {
		t.Errorf("want 'no extractor' error, got %v", err)
	}
}
