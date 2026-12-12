//go:build windows

package main

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// appIcon draws the HeroSSH icon (rounded gradient square with a ">_" prompt) and wraps it as a PNG-in-ICO.
func appIcon() []byte {
	const n = 64
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	inRR := func(x, y, r float64) bool {
		cx, cy := math.Min(math.Max(x, r), n-r), math.Min(math.Max(y, r), n-r)
		return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r
	}
	segDist := func(px, py, ax, ay, bx, by float64) float64 {
		dx, dy := bx-ax, by-ay
		t := math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/(dx*dx+dy*dy)))
		return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			fx, fy := float64(x)+.5, float64(y)+.5
			if !inRR(fx, fy, 14) {
				continue
			}
			t := (fx + fy) / (2 * n)
			c := color.RGBA{uint8(123 + (255-123)*t), uint8(97 + (78-97)*t), uint8(255 + (205-255)*t), 255}
			if segDist(fx, fy, 16, 20, 30, 32) < 4 || segDist(fx, fy, 30, 32, 16, 44) < 4 || segDist(fx, fy, 34, 46, 49, 46) < 4 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var pb bytes.Buffer
	_ = png.Encode(&pb, img)
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, []uint16{0, 1, 1})
	b.Write([]byte{n, n, 0, 0})
	_ = binary.Write(&b, binary.LittleEndian, []uint16{1, 32})
	_ = binary.Write(&b, binary.LittleEndian, uint32(pb.Len()))
	_ = binary.Write(&b, binary.LittleEndian, uint32(22))
	b.Write(pb.Bytes())
	return b.Bytes()
}

func setWindowIcon(hwnd unsafe.Pointer) {
	path := filepath.Join(dataDir(), "herossh.ico")
	if err := os.WriteFile(path, appIcon(), 0o600); err != nil {
		return
	}
	u32 := windows.NewLazySystemDLL("user32.dll")
	load, send := u32.NewProc("LoadImageW"), u32.NewProc("SendMessageW")
	p, _ := windows.UTF16PtrFromString(path)
	for _, sz := range []uintptr{32, 16} {
		h, _, _ := load.Call(0, uintptr(unsafe.Pointer(p)), 1 /*IMAGE_ICON*/, sz, sz, 0x10 /*LR_LOADFROMFILE*/)
		if h != 0 {
			which := uintptr(1) // ICON_BIG
			if sz == 16 {
				which = 0
			}
			_, _, _ = send.Call(uintptr(hwnd), 0x80 /*WM_SETICON*/, which, h)
		}
	}
}

//go:embed web/xterm.js
var xtermJS string

//go:embed web/xterm.css
var xtermCSS string

//go:embed web/addon-fit.js
var fitJS string

//go:embed web/addon-webgl.js
var webglJS string

//go:embed web/addon-unicode11.js
var uni11JS string

//go:embed web/addon-web-links.js
var linksJS string

//go:embed web/addon-search.js
var searchJS string

//go:embed web/hero.js
var heroJS string

const guiHTML = `<!doctype html><html><head><meta charset="utf-8"><title>{{TITLE}}</title>
<style>{{XCSS}}
:root{--bg:{{BG}};--fg:{{FG}};--bar:{{BAR}};--dim:{{DIM}};--acc:{{ACC}};--acc2:{{ACC2}}}
*{box-sizing:border-box}
html,body{margin:0;height:100%;background:var(--bg);overflow:hidden;color:var(--fg);
  font:12px/1 'Segoe UI',system-ui,sans-serif;user-select:none}
#app{display:flex;flex-direction:column;height:100%}
#t{flex:1;min-height:0;padding:{{PAD}}px;position:relative}
.xterm-viewport{background:var(--bg)!important}
.bar{display:flex;align-items:center;gap:14px;height:26px;padding:0 12px;background:var(--bar);color:var(--dim);white-space:nowrap}
.bar b{color:var(--fg);font-weight:600}
.bar .acc{color:var(--acc)}
.bar .sp{flex:1}
#top{border-bottom:1px solid color-mix(in srgb,var(--acc) 35%,transparent)}
#bot{border-top:1px solid color-mix(in srgb,var(--acc) 35%,transparent)}
.dot{width:8px;height:8px;border-radius:50%;background:var(--acc);box-shadow:0 0 8px var(--acc)}
#sbar{display:none;position:absolute;top:8px;right:18px;z-index:10;gap:4px;align-items:center;padding:5px 6px;
  background:var(--bar);border:1px solid var(--acc);border-radius:8px;box-shadow:0 6px 24px #0008}
#sbar input{background:var(--bg);color:var(--fg);border:1px solid #fff2;border-radius:5px;padding:4px 8px;width:200px;outline:none;user-select:text}
#sbar button{background:none;border:0;color:var(--fg);cursor:pointer;padding:3px 7px;border-radius:5px;font-size:13px}
#sbar button:hover{background:#fff2}
@keyframes hsIn{from{opacity:0}to{opacity:1}}
@keyframes hsPop{from{opacity:0;transform:translateY(-6px) scale(.98)}to{opacity:1;transform:none}}
#app{animation:hsIn .25s ease-out}
#sbar{animation:hsPop .14s ease-out}
.bar b,#sbar button{transition:color .15s,background .15s}
#toast{position:absolute;left:50%;bottom:16px;transform:translate(-50%,8px);z-index:20;max-width:80%;padding:8px 14px;
  background:var(--bar);color:var(--fg);border:1px solid var(--acc);border-radius:8px;box-shadow:0 6px 24px #0008;
  opacity:0;pointer-events:none;transition:opacity .2s,transform .2s}
#toast.on{opacity:1;transform:translate(-50%,0)}
body.dropping #t{outline:2px dashed var(--acc);outline-offset:-6px}
@media (prefers-reduced-motion:reduce){#app,#sbar{animation:none}#toast{transition:none}}
body.framed #app{padding:10px;background:linear-gradient(135deg,var(--acc),var(--acc2))}
body.framed #t{border-radius:10px;background:var(--bg);box-shadow:0 8px 30px #0009}
body.framed .bar{border-radius:10px 10px 0 0}
</style></head><body class="{{CLS}}"><div id="app">
{{TOP}}
<div id="t"><div id="toast"></div><div id="sbar"><input id="sin" placeholder="search…" spellcheck="false"><button id="sprev">↑</button><button id="snext">↓</button><button id="sclose">✕</button></div></div>
{{BOT}}
</div>
<script>{{XJS}}</script><script>{{FITJS}}</script><script>{{WEBGL}}</script><script>{{UNI}}</script><script>{{LINKS}}</script><script>{{SEARCH}}</script>
<script>window.HS={{CFG}};</script><script>{{HERO}}</script>
</body></html>`

func jsStr(s string) string { b, _ := json.Marshal(s); return string(b) }

func buildGUIHTML(title, name string, cfg Settings, th Theme) string {
	bar := mixHex(th.BG, th.FG, 0.07)
	dim := mixHex(th.BG, th.FG, 0.55)
	top, bot, cls := "", "", ""
	hdr := `<div class="bar" id="top"><span class="dot"></span><b>` + html.EscapeString(name) + `</b><span class="acc" id="ttl"></span><span class="sp"></span><span id="clk"></span></div>`
	stat := `<div class="bar" id="bot"><span class="dot"></span><b>` + html.EscapeString(name) + `</b><span class="sp"></span>` +
		`<span id="dim"></span><span id="fsz"></span><span id="rend"></span><span>` + html.EscapeString(th.Name) + `</span><span id="clk"></span></div>`
	switch cfg.WinLayout {
	case "statusbar":
		bot = stat
	case "header":
		top = hdr
	case "full":
		top, bot = hdr, stat
	case "framed":
		cls, top = "framed", hdr
	}
	cfgJS := fmt.Sprintf(`{noWebgl:%t,font:%s,fontSize:%d,blink:%t,cursor:%s,scrollback:%d,lineHeight:%g,copyOnSelect:%t,rightClickPaste:%t,linkCtrl:%t,theme:{background:%s,foreground:%s,cursor:%s,selectionBackground:%s%s}}`,
		os.Getenv("HEROSSH_NO_WEBGL") != "", jsStr(strings.ReplaceAll(cfg.cssFontStack(), `"`, ``)), cfg.FontSize, cfg.Blink, jsStr(cfg.Cursor), cfg.Scrollback, cfg.LineHeight,
		cfg.CopyOnSelect, cfg.RightClickPaste, cfg.LinkCtrl, jsStr(th.BG), jsStr(th.FG), jsStr(th.Cursor), jsStr(th.Selection), ansiPalette(th))
	return strings.NewReplacer("{{TITLE}}", html.EscapeString(title), "{{XCSS}}", xtermCSS, "{{BG}}", th.BG, "{{FG}}", th.FG,
		"{{BAR}}", bar, "{{DIM}}", dim, "{{ACC}}", th.A1, "{{ACC2}}", th.A2, "{{PAD}}", strconv.Itoa(cfg.WinPadding), "{{CLS}}", cls,
		"{{TOP}}", top, "{{BOT}}", bot, "{{XJS}}", xtermJS, "{{FITJS}}", fitJS, "{{WEBGL}}", webglJS, "{{UNI}}", uni11JS,
		"{{LINKS}}", linksJS, "{{SEARCH}}", searchJS, "{{CFG}}", cfgJS, "{{HERO}}", heroJS).Replace(guiHTML)
}

// runGUI opens an own window (WebView2 + xterm.js) and runs the SSH session in-process.
func runGUI(name string) error {
	data := filepath.Join(dataDir(), "webview")
	_ = os.MkdirAll(data, 0o700)

	title := "HeroSSH - " + name
	cfg := LoadSettings()
	th := themeByName(cfg.SessTheme)
	// A hidden or covered window must not get its timers and rendering throttled: output would crawl.
	if os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS") == "" {
		os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS",
			"--disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows")
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath: data,
		WindowOptions: webview2.WindowOptions{
			Title: title, Width: 1000, Height: 640, Center: true,
		},
	})
	if w == nil {
		return fmt.Errorf("WebView2 runtime not found (install Microsoft Edge WebView2)")
	}
	defer w.Destroy()
	w.SetTitle(title)
	setWindowIcon(w.Window())

	// SSH runs inside this very process: no ConPTY between it and xterm.js (ConPTY re-renders
	// full-screen apps and duplicates lines on Windows 10). Output goes straight to the webview.
	g := newGuiConsole()
	guiIO, inWindow = g, true
	// Output goes through a flow-controlled pump: one chunk in flight, the window acknowledges it once
	// xterm.js has parsed it, and a runaway program is slowed down by backpressure instead of freezing us.
	pump := newOutPump(func(seq int, b64 string) {
		js := "hsWrite(" + strconv.Itoa(seq) + ",'" + b64 + "')"
		w.Dispatch(func() { w.Eval(js) })
	})
	con = pump
	_ = w.Bind("goOpen", func(u string) {
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
		}
	})
	_ = w.Bind("goTitle", func(s string) { w.Dispatch(func() { w.SetTitle(s) }) })
	_ = w.Bind("goIn", func(s string) { g.push(s) })
	_ = w.Bind("goAck", func(seq int) { go pump.ack(seq) })
	_ = w.Bind("goClipGet", func() string { return clipGet() })
	_ = w.Bind("goClipSet", func(s string) bool { return clipSet(s) })
	_ = w.Bind("goResize", func(cols, rows int) { g.setSize(cols, rows) })
	var started sync.Once
	_ = w.Bind("goReady", func(cols, rows int) {
		g.setSize(cols, rows)
		pump.setReady()
		started.Do(func() {
			go func() {
				windowSession(name)
				pump.drain(1500 * time.Millisecond) // let the last output reach the screen first
				w.Dispatch(func() { w.Terminate() })
			}()
		})
	})

	w.SetHtml(buildGUIHTML(title, name, cfg, th))
	w.Dispatch(func() { w.SetTitle(title) })
	w.Run()
	return nil
}

// ansiPalette: 16 rang-e ANSI az roye theme (ls, vim, htop ... ham theme mishan).
func ansiPalette(th Theme) string {
	br := func(c string) string { return mixHex(c, "#ffffff", 0.25) }
	p := [][2]string{
		{"black", mixHex(th.BG, th.FG, 0.2)}, {"red", th.Red}, {"green", th.Green}, {"yellow", th.Yellow},
		{"blue", th.A2}, {"magenta", th.A1}, {"cyan", th.A3}, {"white", mixHex(th.FG, th.BG, 0.15)},
	}
	s := ""
	for _, e := range p {
		b := "bright" + strings.ToUpper(e[0][:1]) + e[0][1:]
		bc := br(e[1])
		if e[0] == "black" {
			bc = mixHex(th.BG, th.FG, 0.45)
		}
		s += fmt.Sprintf(",%s:'%s',%s:'%s'", e[0], e[1], b, bc)
	}
	return s
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
