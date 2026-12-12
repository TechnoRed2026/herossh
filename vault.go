package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"golang.org/x/crypto/argon2"
)

// Encrypted sessions.json: "HSVAULT1" | salt(16) | nonce(12) | AES-256-GCM(json).
// Key = Argon2id(master password, salt, t=3, m=64MiB, p=4). The key (not the password)
// is passed to child windows through HEROSSH_VK so you unlock only once.

var vaultMagic = []byte("HSVAULT1")

const vaultEnv = "HEROSSH_VK"

var errWrongPass = errors.New("wrong master password")

func deriveKey(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 3, 64*1024, 4, 32)
}

func isVault(data []byte) bool { return bytes.HasPrefix(data, vaultMagic) }

func vaultSalt(data []byte) []byte { return data[len(vaultMagic) : len(vaultMagic)+16] }

func vaultSeal(key, salt, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append(append([]byte{}, vaultMagic...), salt...), nonce...)
	return g.Seal(out, nonce, plain, vaultMagic), nil
}

func vaultOpen(key, data []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	h := len(vaultMagic) + 16
	if len(data) < h+g.NonceSize()+g.Overhead() {
		return nil, errors.New("vault file is truncated")
	}
	p, err := g.Open(nil, data[h:h+g.NonceSize()], data[h+g.NonceSize():], vaultMagic)
	if err != nil {
		return nil, errWrongPass
	}
	return p, nil
}

func newSalt() []byte {
	s := make([]byte, 16)
	_, _ = rand.Read(s)
	return s
}

// unlockKey gets the vault key: env key -> env password -> interactive prompt.
func unlockKey(data []byte, interactive bool) ([]byte, error) {
	salt := vaultSalt(data)
	if v := os.Getenv(vaultEnv); v != "" {
		if k, err := hex.DecodeString(v); err == nil && len(k) == 32 {
			if _, err := vaultOpen(k, data); err == nil {
				return k, nil
			}
		}
	}
	if p := os.Getenv("HEROSSH_PASSWORD"); p != "" {
		k := deriveKey(p, salt)
		if _, err := vaultOpen(k, data); err == nil {
			return k, nil
		}
		return nil, errWrongPass
	}
	if !interactive {
		return nil, errors.New("data is encrypted: set HEROSSH_PASSWORD or unlock via the manager first")
	}
	for try := 0; try < 3; try++ {
		p, err := readSecret("  🔒 master password: ")
		if err != nil {
			return nil, err
		}
		k := deriveKey(p, salt)
		if _, err := vaultOpen(k, data); err == nil {
			return k, nil
		}
		fmt.Fprintln(con, "  "+errWrongPass.Error())
	}
	return nil, errWrongPass
}
