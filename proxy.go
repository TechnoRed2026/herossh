package main

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

type proxySpec struct {
	Type, Host string
	Port       int
	User, Pass string
}

func (p proxySpec) addr() string { return net.JoinHostPort(p.Host, strconv.Itoa(p.Port)) }

func (p proxySpec) String() string {
	if p.Type == "" {
		return "direct"
	}
	return p.Type + "://" + p.addr()
}

// globalProxy is the Settings → Proxy value, used by sessions set to "default".
func globalProxy(set Settings) proxySpec {
	switch set.GProxyType {
	case "socks4", "socks5", "http":
		if set.GProxyHost == "" || set.GProxyPort == 0 {
			return proxySpec{}
		}
		return proxySpec{set.GProxyType, set.GProxyHost, set.GProxyPort, set.GProxyUser, decryptSecret(set.GProxyPass)}
	case "system":
		return systemProxy()
	}
	return proxySpec{}
}

func resolveProxy(s *Session) proxySpec { return resolveProxyWith(s, gset) }

func resolveProxyWith(s *Session, set Settings) proxySpec {
	switch s.ProxyType {
	case "":
		return globalProxy(set) // default = follow global setting
	case "none":
		return proxySpec{}
	case "socks4", "socks5", "http":
		return proxySpec{s.ProxyType, s.ProxyHost, s.ProxyPort, s.ProxyUser, decryptSecret(s.ProxyPass)}
	case "system":
		return systemProxy()
	}
	return proxySpec{}
}

// parseProxyURL accepts "host:port", "socks5://user:pass@h:p", "http://h:p", ...
func parseProxyURL(raw, defType string) proxySpec {
	raw = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "/"))
	if raw == "" {
		return proxySpec{}
	}
	if !strings.Contains(raw, "://") {
		raw = defType + "://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return proxySpec{}
	}
	var typ string
	switch strings.ToLower(u.Scheme) {
	case "socks4", "socks4a":
		typ = "socks4"
	case "socks", "socks5", "socks5h":
		typ = "socks5"
	case "http", "https":
		typ = "http"
	default:
		return proxySpec{}
	}
	port, _ := strconv.Atoi(u.Port())
	if port == 0 {
		port = map[string]int{"socks4": 1080, "socks5": 1080, "http": 8080}[typ]
	}
	ps := proxySpec{Type: typ, Host: u.Hostname(), Port: port}
	if u.User != nil {
		ps.User = u.User.Username()
		ps.Pass, _ = u.User.Password()
	}
	return ps
}

func dialVia(p proxySpec, target string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	switch p.Type {
	case "":
		return d.Dial("tcp", target)
	case "socks5":
		var auth *proxy.Auth
		if p.User != "" {
			auth = &proxy.Auth{User: p.User, Password: p.Pass}
		}
		dl, err := proxy.SOCKS5("tcp", p.addr(), auth, d)
		if err != nil {
			return nil, err
		}
		return dl.Dial("tcp", target)
	case "socks4":
		return dialSocks4(d, p, target)
	case "http":
		return dialHTTP(d, p, target)
	}
	return nil, fmt.Errorf("unknown proxy type %q", p.Type)
}

// SOCKS4 / SOCKS4a (hostname resolved by proxy when target isn't an IPv4)
func dialSocks4(d *net.Dialer, p proxySpec, target string) (net.Conn, error) {
	host, portS, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	port, _ := strconv.Atoi(portS)
	c, err := d.Dial("tcp", p.addr())
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	ip := net.ParseIP(host).To4()
	is4a := ip == nil
	if is4a {
		ip = net.IPv4(0, 0, 0, 1).To4()
	}
	req := []byte{4, 1, byte(port >> 8), byte(port)}
	req = append(req, ip...)
	req = append(append(req, p.User...), 0)
	if is4a {
		req = append(append(req, host...), 0)
	}
	if _, err := c.Write(req); err != nil {
		c.Close()
		return nil, err
	}
	resp := make([]byte, 8)
	if _, err := io.ReadFull(c, resp); err != nil {
		c.Close()
		return nil, err
	}
	if resp[1] != 0x5a {
		c.Close()
		return nil, fmt.Errorf("socks4: request rejected (0x%02x)", resp[1])
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

type bufConn struct {
	net.Conn
	r *bufio.Reader
}

func (b *bufConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func dialHTTP(d *net.Dialer, p proxySpec, target string) (net.Conn, error) {
	c, err := d.Dial("tcp", p.addr())
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	req := "CONNECT " + target + " HTTP/1.1\r\nHost: " + target + "\r\n"
	if p.User != "" {
		req += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(p.User+":"+p.Pass)) + "\r\n"
	}
	if _, err := io.WriteString(c, req+"\r\n"); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != 200 {
		c.Close()
		return nil, fmt.Errorf("http proxy: %s", resp.Status)
	}
	_ = c.SetDeadline(time.Time{})
	return &bufConn{Conn: c, r: br}, nil
}
