package main

// The server monitor. Over the SSH connection a terminal already has, a short script reads
// what Linux keeps in /proc; speeds and percentages are worked out here from two readings.

import (
	"bytes"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// monitorItems are the things the monitor bar can show, as named in the settings.
var monitorItems = []string{"host", "os", "cpu", "load", "ram", "swap", "disk", "io", "net", "traffic",
	"uptime", "users", "procs", "tcp", "temp", "gpu", "docker", "top", "ping"}

const defaultMonitorItems = "host,cpu,ram,disk,net,uptime,users"

// cleanMonitorItems keeps the known names, each once, in the order given.
func cleanMonitorItems(list string) string {
	known := map[string]bool{}
	for _, k := range monitorItems {
		known[k] = true
	}
	var out []string
	for _, k := range strings.Split(list, ",") {
		if known[k] {
			out = append(out, k)
			known[k] = false
		}
	}
	return strings.Join(out, ",")
}

// monitorScript is run by sh on the server. Every part may be missing there, so each stays quiet.
func monitorScript(users, top, gpu, docker bool) string {
	s := `export LC_ALL=C
exec 2>/dev/null
sec() { echo "@@$1"; }
sec sys; uname -s; uname -r; uname -m; uname -n
sec os; cat /etc/os-release
sec stat; grep '^cpu' /proc/stat
sec load; cat /proc/loadavg
sec up; cat /proc/uptime
sec mem; cat /proc/meminfo
sec net; cat /proc/net/dev
sec nics; for i in /sys/class/net/*; do [ -e "$i/device" ] && echo "${i##*/}"; done
sec io; cat /proc/diskstats
sec disks; for i in /sys/block/*; do [ -e "$i/device" ] && echo "${i##*/}"; done
sec df; df -P -k -l || df -P -k
sec tcp; cat /proc/net/tcp /proc/net/tcp6 | awk '$4=="01"{n++} END{print n+0}'
sec temp; cat /sys/class/thermal/thermal_zone*/temp /sys/class/hwmon/hwmon*/temp*_input
sec procs; ls /proc | grep -c '^[0-9]'
`
	if users {
		s += "sec who; who\n"
	}
	if top {
		s += "sec top; ps -eo pid=,user=,pcpu=,pmem=,comm= --sort=-pcpu | head -n 14\n"
	}
	if gpu {
		s += "sec gpu; command -v nvidia-smi >/dev/null && nvidia-smi --query-gpu=name,utilization.gpu,memory.used,memory.total,temperature.gpu --format=csv,noheader,nounits\n"
	}
	if docker {
		s += `sec docker; command -v docker >/dev/null && ids=$(docker ps -q) && echo "$ids" | grep -c .` + "\n"
	}
	return s + "sec end\n"
}

type monCPU struct{ busy, total uint64 }
type monPair struct{ a, b uint64 } // received and sent, or read and written, in bytes

// monRaw is one reading, before anything is compared.
type monRaw struct {
	uptime float64
	cpu    []monCPU // all together first, then each core
	net    map[string]monPair
	nics   map[string]bool // real network cards
	io     map[string]monPair
	disks  map[string]bool // real disks
	view   monView
}

type monDisk struct {
	Mount string  `json:"mount"`
	FS    string  `json:"fs"`
	Used  uint64  `json:"used"`
	Size  uint64  `json:"size"`
	Pct   float64 `json:"pct"`
}

type monIface struct {
	Name string  `json:"name"`
	Down float64 `json:"down"`
	Up   float64 `json:"up"`
	Rx   uint64  `json:"rx"`
	Tx   uint64  `json:"tx"`
}

type monGPU struct {
	Name     string  `json:"name"`
	Use      float64 `json:"use"`
	MemUsed  uint64  `json:"memUsed"`
	MemTotal uint64  `json:"memTotal"`
	Temp     float64 `json:"temp"`
}

type monProc struct {
	PID  int     `json:"pid"`
	User string  `json:"user"`
	CPU  float64 `json:"cpu"`
	Mem  float64 `json:"mem"`
	Name string  `json:"name"`
}

// monView is what the page shows. Sizes are bytes, speeds bytes per second.
type monView struct {
	Host      string     `json:"host"`
	OS        string     `json:"os"`
	Kernel    string     `json:"kernel"`
	Cores     int        `json:"cores"`
	CPU       float64    `json:"cpu"`
	PerCore   []float64  `json:"perCore"`
	Load      []float64  `json:"load"`
	MemUsed   uint64     `json:"memUsed"`
	MemTotal  uint64     `json:"memTotal"`
	MemCache  uint64     `json:"memCache"`
	SwapUsed  uint64     `json:"swapUsed"`
	SwapTotal uint64     `json:"swapTotal"`
	Disks     []monDisk  `json:"disks"`
	Read      float64    `json:"read"`
	Write     float64    `json:"write"`
	Down      float64    `json:"down"`
	Up        float64    `json:"up"`
	Rx        uint64     `json:"rx"`
	Tx        uint64     `json:"tx"`
	Ifaces    []monIface `json:"ifaces"`
	Uptime    float64    `json:"uptime"`
	Users     []string   `json:"users"` // one per login; null when not asked for
	Procs     int        `json:"procs"`
	TCP       int        `json:"tcp"`
	Temp      float64    `json:"temp"` // degrees C, 0 when the server has no sensor
	GPUs      []monGPU   `json:"gpus"`
	Docker    int        `json:"docker"` // running containers, -1 when unknown
	Top       []monProc  `json:"top"`
	Ping      float64    `json:"ping"` // milliseconds
}

func num(s string) uint64 {
	n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
	return n
}

func dec(s string) float64 {
	n, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return n
}

// clip keeps one line of text from the server to a sensible length.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120])
	}
	return s
}

func parseMonitor(text string) (*monRaw, error) {
	part := map[string][]string{}
	name := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "@@") {
			name = line[2:]
			part[name] = []string{}
		} else if name != "" && line != "" && len(part[name]) < 2000 {
			part[name] = append(part[name], line)
		}
	}
	if _, done := part["end"]; !done {
		return nil, errors.New("the server did not answer the monitor (it needs a Linux server with a normal shell)")
	}
	sys := append(part["sys"], "", "", "", "")
	if len(part["stat"]) == 0 {
		who := clip(sys[0])
		if who == "" {
			who = "this system"
		}
		return nil, errors.New("the monitor reads Linux servers; " + who + " is not supported")
	}
	r := &monRaw{net: map[string]monPair{}, nics: map[string]bool{}, io: map[string]monPair{}, disks: map[string]bool{}}
	v := &r.view
	v.Host, v.Kernel = clip(sys[3]), clip(sys[0]+" "+sys[1]+" "+sys[2])
	for _, l := range part["os"] {
		if s, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			v.OS = clip(strings.Trim(s, `"'`))
		}
	}
	for _, l := range part["stat"] {
		f := strings.Fields(l)
		if len(f) < 6 || len(r.cpu) > 1024 {
			continue
		}
		var c monCPU
		for i := 1; i < len(f) && i <= 8; i++ { // guest time is already inside user time
			c.total += num(f[i])
		}
		c.busy = c.total - min(c.total, num(f[4])+num(f[5])) // idle and waiting for disks
		r.cpu = append(r.cpu, c)
	}
	v.Cores = max(len(r.cpu)-1, 1)
	if f := strings.Fields(first(part["load"])); len(f) >= 3 {
		v.Load = []float64{dec(f[0]), dec(f[1]), dec(f[2])}
	}
	if f := strings.Fields(first(part["up"])); len(f) > 0 {
		r.uptime = dec(f[0])
		v.Uptime = r.uptime
	}
	mem := map[string]uint64{}
	for _, l := range part["mem"] {
		if f := strings.Fields(l); len(f) >= 2 {
			mem[strings.TrimSuffix(f[0], ":")] = num(f[1]) * 1024
		}
	}
	free, ok := mem["MemAvailable"]
	if !ok {
		free = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	v.MemTotal, v.MemCache = mem["MemTotal"], mem["Buffers"]+mem["Cached"]
	v.MemUsed = v.MemTotal - min(v.MemTotal, free)
	v.SwapTotal = mem["SwapTotal"]
	v.SwapUsed = v.SwapTotal - min(v.SwapTotal, mem["SwapFree"])
	for _, l := range part["net"] {
		iface, rest, ok := strings.Cut(l, ":")
		f := strings.Fields(rest)
		if iface = strings.TrimSpace(iface); ok && iface != "lo" && len(f) >= 9 && len(r.net) < 256 {
			r.net[iface] = monPair{num(f[0]), num(f[8])}
		}
	}
	for _, l := range part["nics"] {
		r.nics[strings.TrimSpace(l)] = true
	}
	for _, l := range part["io"] {
		if f := strings.Fields(l); len(f) >= 10 && len(r.io) < 4096 {
			r.io[f[2]] = monPair{num(f[5]) * 512, num(f[9]) * 512}
		}
	}
	for _, l := range part["disks"] {
		r.disks[strings.TrimSpace(l)] = true
	}
	v.Disks = parseDF(part["df"])
	v.TCP = int(num(first(part["tcp"])))
	for _, l := range part["temp"] {
		if t := dec(l) / 1000; t > v.Temp && t < 150 {
			v.Temp = t
		}
	}
	v.Procs = int(num(first(part["procs"])))
	if who, asked := part["who"]; asked {
		v.Users = []string{}
		for _, l := range who {
			v.Users = append(v.Users, clip(strings.Join(strings.Fields(l), " ")))
		}
	}
	for _, l := range part["top"] {
		f := strings.Fields(l)
		if len(f) < 5 || len(v.Top) >= 10 {
			continue
		}
		p := monProc{PID: int(num(f[0])), User: clip(f[1]), CPU: dec(f[2]), Mem: dec(f[3]), Name: clip(strings.Join(f[4:], " "))}
		if p.Name != "ps" && p.Name != "head" { // the monitor itself
			v.Top = append(v.Top, p)
		}
	}
	for _, l := range part["gpu"] {
		if f := strings.Split(l, ","); len(f) == 5 && len(v.GPUs) < 16 {
			v.GPUs = append(v.GPUs, monGPU{clip(f[0]), dec(f[1]), num(f[2]) << 20, num(f[3]) << 20, dec(f[4])})
		}
	}
	v.Docker = -1
	if d := part["docker"]; len(d) == 1 {
		v.Docker = int(num(d[0]))
	}
	return r, nil
}

func first(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}

// parseDF reads "df -P -k" and leaves out what is not a disk (memory, snaps, repeats).
func parseDF(lines []string) []monDisk {
	out := []monDisk{}
	seen := map[string]bool{}
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 6 || len(out) >= 64 {
			continue
		}
		fs, mount := f[0], strings.Join(f[5:], " ")
		size, used, avail := num(f[1])*1024, num(f[2])*1024, num(f[3])*1024
		if size < 1<<20 && mount != "/" || size == 0 || !strings.HasPrefix(mount, "/") {
			continue
		}
		if mount != "/" {
			switch {
			case fs == "tmpfs" || fs == "devtmpfs" || fs == "udev" || fs == "shm" || fs == "overlay" || fs == "none",
				strings.HasPrefix(fs, "/dev/loop"), strings.HasPrefix(mount, "/snap/"),
				strings.HasPrefix(mount, "/dev/"), strings.HasPrefix(mount, "/proc/"), strings.HasPrefix(mount, "/sys/"),
				strings.HasPrefix(mount, "/run/"), seen[fs]:
				continue
			}
		}
		seen[fs] = true
		d := monDisk{Mount: clip(mount), FS: clip(fs), Used: used, Size: size}
		if used+avail > 0 {
			d.Pct = 100 * float64(used) / float64(used+avail)
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

func grown(a, b uint64) uint64 {
	if b < a {
		return 0 // a counter that started again
	}
	return b - a
}

var virtualNics = []string{"veth", "docker", "br-", "virbr", "tun", "tap", "wg", "cni", "flannel", "cali"}

func isVirtualNic(name string) bool {
	for _, p := range virtualNics {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// compareMonitor fills in everything that needs two readings.
func compareMonitor(old, cur *monRaw) monView {
	v := cur.view
	secs := cur.uptime - old.uptime
	if secs <= 0 {
		secs = 1
	}
	v.PerCore = []float64{}
	for i, c := range cur.cpu {
		pct := 0.0
		if i < len(old.cpu) {
			if total := grown(old.cpu[i].total, c.total); total > 0 {
				pct = 100 * float64(min(grown(old.cpu[i].busy, c.busy), total)) / float64(total)
			}
		}
		if i == 0 {
			v.CPU = pct
		} else {
			v.PerCore = append(v.PerCore, pct)
		}
	}
	// the totals count real network cards; in a container, where none show, the plain interfaces
	counted := func(name string) bool {
		for n := range cur.net {
			if cur.nics[n] {
				return cur.nics[name]
			}
		}
		return !isVirtualNic(name)
	}
	v.Ifaces = []monIface{}
	for name, p := range cur.net {
		was, ok := old.net[name]
		if !ok {
			was = p
		}
		i := monIface{Name: clip(name), Rx: p.a, Tx: p.b, Down: float64(grown(was.a, p.a)) / secs, Up: float64(grown(was.b, p.b)) / secs}
		if counted(name) {
			v.Down, v.Up, v.Rx, v.Tx = v.Down+i.Down, v.Up+i.Up, v.Rx+i.Rx, v.Tx+i.Tx
		}
		if !strings.HasPrefix(name, "veth") {
			v.Ifaces = append(v.Ifaces, i)
		}
	}
	sort.Slice(v.Ifaces, func(i, j int) bool { return v.Ifaces[i].Name < v.Ifaces[j].Name })
	for name, p := range cur.io {
		if was, ok := old.io[name]; ok && cur.disks[name] {
			v.Read += float64(grown(was.a, p.a)) / secs
			v.Write += float64(grown(was.b, p.b)) / secs
		}
	}
	return v
}

type monState struct {
	mu   sync.Mutex
	prev *monRaw
	at   time.Time
}

type capBuffer struct {
	bytes.Buffer
	max int
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if c.Len()+len(p) > c.max {
		return 0, errors.New("too much output")
	}
	return c.Buffer.Write(p)
}

// readMonitor runs the script once and times a round trip to the server.
func readMonitor(client *ssh.Client, script string, stop <-chan struct{}) (*monRaw, float64, error) {
	type result struct {
		raw  *monRaw
		ping float64
		err  error
	}
	done := make(chan result, 1)
	var mu sync.Mutex
	var open *ssh.Session
	go func() {
		start := time.Now()
		if _, _, err := client.SendRequest("keepalive@openssh.com", true, nil); err != nil {
			done <- result{err: err}
			return
		}
		ping := float64(time.Since(start).Microseconds()) / 1000
		sess, err := client.NewSession()
		if err != nil {
			done <- result{err: errors.New("the server does not allow a second channel for the monitor")}
			return
		}
		mu.Lock()
		open = sess
		mu.Unlock()
		defer sess.Close()
		out := &capBuffer{max: 1 << 20}
		sess.Stdin, sess.Stdout = strings.NewReader(script), out
		runErr := sess.Run("sh -s") // sh, whatever the login shell is
		raw, err := parseMonitor(out.String())
		if err != nil && runErr != nil && out.Len() == 0 {
			err = errors.New("the server does not allow the monitor to run a command")
		}
		done <- result{raw, ping, err}
	}()
	select {
	case r := <-done:
		return r.raw, r.ping, r.err
	case <-stop:
		return nil, 0, errors.New("that terminal is closed")
	case <-time.After(12 * time.Second):
		mu.Lock()
		if open != nil {
			_ = open.Close()
		}
		mu.Unlock()
		return nil, 0, errors.New("the server took too long to answer the monitor")
	}
}

// monitor reads the server of an open terminal. detail asks for the lists the panel shows too.
func (a *appAPI) monitor(key string, detail bool) (any, error) {
	t := a.term(key)
	if t == nil {
		return nil, errors.New("that terminal is closed")
	}
	cfg := LoadSettings()
	want := map[string]bool{}
	for _, k := range strings.Split(cfg.MonitorItems, ",") {
		want[k] = true
	}
	script := monitorScript(detail || want["users"], detail || want["top"], detail || want["gpu"], detail || want["docker"])

	t.mon.mu.Lock()
	defer t.mon.mu.Unlock()
	old := t.mon.prev
	// a reading from long ago would give an average over the whole gap: start again
	if old != nil && time.Since(t.mon.at) > time.Duration(3*cfg.MonitorEvery+5)*time.Second {
		old = nil
	}
	if old == nil {
		raw, _, err := readMonitor(t.client, script, t.done)
		if err != nil {
			return nil, err
		}
		old = raw
		select {
		case <-time.After(700 * time.Millisecond):
		case <-t.done:
			return nil, errors.New("that terminal is closed")
		}
	}
	cur, ping, err := readMonitor(t.client, script, t.done)
	if err != nil {
		t.mon.prev = nil
		return nil, err
	}
	t.mon.prev, t.mon.at = cur, time.Now()
	v := compareMonitor(old, cur)
	v.Ping = ping
	return v, nil
}
