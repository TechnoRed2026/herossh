package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/crypto/ssh"
)

// listKeys returns private-key-looking files in ~/.ssh (as "~/.ssh/name").
func listKeys() []string {
	dir := expandPath("~/.ssh")
	ents, _ := os.ReadDir(dir)
	skip := map[string]bool{"config": true, "known_hosts": true, "authorized_keys": true, "environment": true}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || skip[n] || strings.HasSuffix(n, ".pub") || strings.HasPrefix(n, "known_hosts") || strings.HasSuffix(n, ".bak") || strings.HasSuffix(n, ".old") {
			continue
		}
		if fi, err := e.Info(); err != nil || fi.Size() > 64*1024 || fi.Size() < 80 {
			continue
		}
		out = append(out, "~/.ssh/"+n)
	}
	sort.Strings(out)
	return out
}

// genKey creates ~/.ssh/herossh_ed25519[.pub] (never overwrites).
func genKey() (string, error) {
	dir := expandPath("~/.ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := "herossh_ed25519"
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			break
		}
		name = fmt.Sprintf("herossh_ed25519_%d", i)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	blk, err := ssh.MarshalPrivateKey(priv, "herossh")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), pem.EncodeToMemory(blk), 0o600); err != nil {
		return "", err
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".pub"), ssh.MarshalAuthorizedKey(sp), 0o644); err != nil {
		return "", err
	}
	return "~/.ssh/" + name, nil
}

func pubKeyOf(path string) string {
	b, err := os.ReadFile(expandPath(path) + ".pub")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
