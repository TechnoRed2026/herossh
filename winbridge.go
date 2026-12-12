package main

import "bytes"

// Inside the GUI window, `herossh --window` runs in a ConPTY. ConPTY swallows a few things that
// full-screen apps (opencode, vim, htop, tmux ...) need, so we tunnel them past it:
//
//	output: DEC private modes (mouse 1000-1016, focus 1004, bracketed paste 2004) are echoed as a
//	        private OSC 7777 that web/hero.js turns back into the real mode for xterm.js.
//	input:  xterm.js mouse reports are sent with ESC replaced by 0x1d (ConPTY drops ESC[<..M);
//	        we turn them back into real escape sequences before they reach the SSH server.
//
// OSC 52 (remote clipboard) already passes through ConPTY and is handled in hero.js.
// (inWindow itself lives in guicon.go)

var bridgeModes = map[string]bool{
	"1000": true, "1001": true, "1002": true, "1003": true, "1004": true,
	"1005": true, "1006": true, "1015": true, "1016": true, "2004": true,
}

func wantsBridge(params string) bool {
	start := 0
	for i := 0; i <= len(params); i++ {
		if i == len(params) || params[i] == ';' {
			if bridgeModes[params[start:i]] {
				return true
			}
			start = i + 1
		}
	}
	return false
}

// modeTap copies the stream unchanged and appends an OSC 7777 after every interesting CSI ? … h/l.
type modeTap struct{ carry []byte }

func (t *modeTap) process(in []byte) []byte {
	data := in
	if len(t.carry) > 0 {
		data = append(append([]byte(nil), t.carry...), in...)
		t.carry = nil
	}
	pre := []byte("\x1b[?")
	out := make([]byte, 0, len(data)+32)
	i := 0
	for i < len(data) {
		j := bytes.IndexByte(data[i:], 0x1b)
		if j < 0 {
			out = append(out, data[i:]...)
			break
		}
		out = append(out, data[i:i+j]...)
		i += j
		rest := data[i:]
		if len(rest) < len(pre) {
			if bytes.HasPrefix(pre, rest) { // sequence may continue in the next chunk
				t.carry = append([]byte(nil), rest...)
				return out
			}
			out = append(out, rest[0])
			i++
			continue
		}
		if !bytes.HasPrefix(rest, pre) {
			out = append(out, 0x1b)
			i++
			continue
		}
		k := len(pre)
		for k < len(rest) && (rest[k] >= '0' && rest[k] <= '9' || rest[k] == ';') {
			k++
		}
		if k >= len(rest) {
			if k < 48 {
				t.carry = append([]byte(nil), rest...)
				return out
			}
			out = append(out, rest[:k]...)
			i += k
			continue
		}
		out = append(out, rest[:k+1]...)
		if c := rest[k]; (c == 'h' || c == 'l') && wantsBridge(string(rest[len(pre):k])) {
			out = append(out, "\x1b]7777;"...)
			out = append(out, c, ';')
			out = append(out, rest[len(pre):k]...)
			out = append(out, 0x07)
		}
		i += k + 1
	}
	return out
}

// untapInput restores mouse reports that hero.js tunnelled as 0x1d[< / 0x1d[M.
func untapInput(b []byte) []byte {
	if bytes.IndexByte(b, 0x1d) < 0 {
		return b
	}
	b = bytes.ReplaceAll(b, []byte("\x1d[<"), []byte("\x1b[<"))
	return bytes.ReplaceAll(b, []byte("\x1d[M"), []byte("\x1b[M"))
}
