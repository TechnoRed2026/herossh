package main

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
	"testing"
)

// Every script and style the page asks for has to be built into the program.
func TestAppPageFiles(t *testing.T) {
	page, err := os.ReadFile("web/app.html")
	if err != nil {
		t.Fatal(err)
	}
	served := appAssets()
	for _, m := range regexp.MustCompile(`(?:src|href)="(/[^"]+\.(?:js|css))"`).FindAllStringSubmatch(string(page), -1) {
		if len(served[m[1]].data) == 0 {
			t.Error("not built in:", m[1])
		}
	}
}

const monSample1 = `@@sys
Linux
6.8.0
x86_64
web-1
@@os
PRETTY_NAME="Ubuntu 24.04 LTS"
@@stat
cpu  100 0 100 800 0 0 0 0 0 0
cpu0 50 0 50 400 0 0 0 0 0 0
cpu1 50 0 50 400 0 0 0 0 0 0
@@load
0.50 0.40 0.30 1/200 999
@@up
1000.00 900.00
@@mem
MemTotal:       1000 kB
MemFree:         100 kB
MemAvailable:    400 kB
Buffers:          50 kB
Cached:          200 kB
SwapTotal:       500 kB
SwapFree:        400 kB
@@net
Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes
    lo: 9999 1 0 0 0 0 0 0 9999 1 0 0 0 0 0 0
  eth0: 1000 1 0 0 0 0 0 0 2000 1 0 0 0 0 0 0
docker0: 5000 1 0 0 0 0 0 0 5000 1 0 0 0 0 0 0
@@nics
eth0
@@io
   8       0 sda 10 0 100 0 10 0 200 0 0 0 0
   8       1 sda1 10 0 100 0 10 0 200 0 0 0 0
@@disks
sda
@@df
Filesystem     1024-blocks    Used Available Capacity Mounted on
/dev/sda1          1000       750       250      75% /
tmpfs               500         0       500       0% /dev/shm
/dev/loop0          100       100         0     100% /snap/core/1
/dev/sdb1          2000       100      1900       5% /mnt/my data
@@tcp
7
@@temp
45000
61500
@@procs
123
@@who
root     pts/0        2026-12-24 10:00 (10.0.0.9)
@@top
  42 root  12.5  3.0 nginx
  43 root  99.0  0.1 ps
@@gpu
@@docker
3
@@end
`

func TestMonitorParse(t *testing.T) {
	a, err := parseMonitor(monSample1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := parseMonitor(monSample1)
	b.uptime += 2
	b.cpu = []monCPU{{a.cpu[0].busy + 50, a.cpu[0].total + 200}, {a.cpu[1].busy + 100, a.cpu[1].total + 100}, a.cpu[2]}
	b.net["eth0"] = monPair{1000 + 4096, 2000 + 2048}
	b.net["docker0"] = monPair{9000, 9000}
	b.io["sda"] = monPair{100*512 + 8192, 200*512 + 4096}
	b.io["sda1"] = monPair{100*512 + 8192, 200*512 + 4096}
	v := compareMonitor(a, b)
	if v.CPU != 25 || v.PerCore[0] != 100 || v.PerCore[1] != 0 || v.Cores != 2 {
		t.Fatal("cpu", v.CPU, v.PerCore)
	}
	if v.Down != 2048 || v.Up != 1024 || v.Rx != 5096 || len(v.Ifaces) != 2 {
		t.Fatal("net", v.Down, v.Up, v.Rx, v.Ifaces)
	}
	if v.Read != 4096 || v.Write != 2048 {
		t.Fatal("io must count whole disks once", v.Read, v.Write)
	}
	if v.MemUsed != 600*1024 || v.SwapUsed != 100*1024 || v.Host != "web-1" || v.OS != "Ubuntu 24.04 LTS" {
		t.Fatal("memory or names", v.MemUsed, v.SwapUsed, v.Host, v.OS)
	}
	if len(v.Disks) != 2 || v.Disks[0].Pct != 75 || v.Disks[1].Mount != "/mnt/my data" {
		t.Fatal("disks", v.Disks)
	}
	if v.Temp != 61.5 || v.TCP != 7 || v.Procs != 123 || v.Docker != 3 || len(v.Users) != 1 || len(v.Top) != 1 || v.Top[0].Name != "nginx" {
		t.Fatal("rest", v.Temp, v.TCP, v.Procs, v.Docker, v.Users, v.Top)
	}
	if _, err := parseMonitor("Microsoft Windows"); err == nil {
		t.Fatal("garbage must be refused")
	}
	if _, err := parseMonitor("@@sys\nFreeBSD\n@@stat\n@@end\n"); err == nil || err.Error() != "the monitor reads Linux servers; FreeBSD is not supported" {
		t.Fatal(err)
	}
	if got := cleanMonitorItems("cpu,nope,ram,cpu"); got != "cpu,ram" {
		t.Fatal(got)
	}
}

// The monitor over a real SSH connection, reading the computer the test runs on.
func TestAppMonitor(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs /proc")
	}
	testHome(t)
	port := testSFTP(t)
	a := newAppAPI()
	defer a.closeAll()
	id := call(t, a, "saveSession", map[string]any{"name": "srv", "host": "127.0.0.1", "port": port, "user": "u", "password": "secret"})["id"].(string)
	call(t, a, "trust", call(t, a, "termOpen", map[string]any{"id": id})["needTrust"])
	term := call(t, a, "termOpen", map[string]any{"id": id})["term"].(string)
	for _, detail := range []bool{false, true, true} {
		raw, _ := json.Marshal(map[string]any{"term": term, "detail": detail})
		got, err := a.Call("monitor", raw)
		if err != nil {
			t.Fatal(err)
		}
		v := got.(monView)
		if v.MemTotal == 0 || v.MemUsed == 0 || v.Cores < 1 || len(v.PerCore) < 1 || len(v.Disks) == 0 || v.Uptime == 0 || v.Procs == 0 || v.Host == "" {
			t.Fatalf("%+v", v)
		}
		if detail && len(v.Top) == 0 {
			t.Log("no process list here")
		}
		t.Logf("cpu %.0f%% mem %d/%d disks %v down %.0f temp %.0f ping %.1fms", v.CPU, v.MemUsed>>20, v.MemTotal>>20, v.Disks, v.Down, v.Temp, v.Ping)
	}
	a.termClose(term)
	if _, err := a.Call("monitor", []byte(`{"term":"`+term+`"}`)); err == nil {
		t.Fatal("a closed terminal has no monitor")
	}
}
