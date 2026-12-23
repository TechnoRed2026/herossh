package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var (
	version = "1.0.22"
	build   = "dev" // set by update scripts: -X main.build=...
)

var useIcons = true
var flagNoIcons bool

// Nerd Font glyph + ASCII fallback
var icons = map[string][2]string{
	"server": {"\uf233", "#"},
	"key":    {"\uf084", "k"},
	"lock":   {"\uf023", "*"},
	"search": {"\uf002", "/"},
	"bolt":   {"\uf0e7", "+"},
	"shield": {"\uf132", "~"},
	"plug":   {"\uf1e6", ">"},
	"user":   {"\uf007", "@"},
	"globe":  {"\uf0ac", "o"},
	"folder": {"\uf07b", "/"},
	"clock":  {"\uf017", "t"},
	"tag":    {"\uf02b", "-"},
	"check":  {"\uf00c", "v"},
	"cross":  {"\uf00d", "x"},
	"import": {"\uf019", "<"},
	"term":   {"\uf120", ">"},
	"win":    {"\uf17a", "W"},
	"linux":  {"\uf17c", "L"},
	"unlock": {"\uf09c", "o"},
	"plus":   {"\uf067", "+"},
	"up":     {"\uf062", "^"},
	"bug":    {"\uf188", "!"},
	"trash":  {"\uf014", "-"},
	"cal":    {"\uf073", "@"},
	"rocket": {"\uf135", ">"},
}

func icon(name string) string {
	v, ok := icons[name]
	if !ok {
		return "?"
	}
	if useIcons {
		return v[0]
	}
	return v[1]
}

func main() {
	noIcons := flag.Bool("no-icons", false, "disable Nerd Font icons")
	showVer := flag.Bool("version", false, "print version")
	window := flag.Bool("window", false, "internal: session running inside the GUI window")
	update := flag.Bool("update", false, "update HeroSSH (same as: herossh update)")
	mcp := flag.Bool("mcp", false, "run as MCP server (stdio)")
	gui := flag.Bool("gui", false, "internal: open GUI window for a session")
	flag.Usage = func() {
		fmt.Println("HeroSSH " + version + " — TUI SSH manager (Windows · Linux)\n\nusage:\n  herossh               open the manager\n  herossh gui            open the graphical manager\n  herossh <name|host>    connect directly to a saved session\n  herossh update         pull the latest source, rebuild and replace this binary (--deps, --force)\n  herossh font           check for / install the JetBrainsMono Nerd Font (--check)\n  herossh install        copy this binary into place and add it to PATH\n  herossh --no-icons     ASCII icons (no Nerd Font)")
	}
	flag.Parse()
	if *showVer {
		fmt.Println("herossh", version, build)
		return
	}
	if *mcp {
		if err := runMCP(); err != nil {
			fmt.Fprintln(os.Stderr, "herossh:", err)
			os.Exit(1)
		}
		return
	}
	inWindow = *window
	flagNoIcons = *noIcons || os.Getenv("HEROSSH_NO_ICONS") != ""
	useIcons = !*noIcons && os.Getenv("HEROSSH_NO_ICONS") == "" && !LoadSettings().NoIcons

	setUTF8Console()
	restore := enableVT()
	defer restore()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)

	if *gui && flag.NArg() > 0 { // window host needs no data; the child session unlocks itself
		if err := runGUI(flag.Arg(0)); err != nil {
			fmt.Fprintln(os.Stderr, "herossh:", err)
			os.Exit(1)
		}
		return
	}

	if flag.Arg(0) == "gui" { // the graphical manager unlocks the store itself
		if err := runApp(); err != nil {
			fmt.Fprintln(os.Stderr, "herossh:", err)
			os.Exit(1)
		}
		return
	}

	if a := flag.Arg(0); a == "install" || a == "font" || a == "update" || *update {
		restore() // plain line-by-line output below: undo the TUI's "no automatic carriage return"
		restore = enableVTPlain()
	}
	if a := flag.Arg(0); a == "install" || a == "font" { // herossh install | herossh font [name] [--check]
		run := runInstall
		if a == "font" {
			run = runFont
		}
		if err := run(flag.Args()[1:]); err != nil {
			fmt.Fprintln(os.Stderr, "herossh:", err)
			os.Exit(1)
		}
		return
	}

	if *update || flag.Arg(0) == "update" { // herossh update [--deps]: pull, rebuild, replace this binary
		args := flag.Args()
		if len(args) > 0 && args[0] == "update" {
			args = args[1:]
		}
		if err := runUpdate(args); err != nil {
			fmt.Fprintln(os.Stderr, "herossh:", err)
			os.Exit(1)
		}
		return
	}

	st, err := LoadStore()
	if err != nil {
		fmt.Fprintln(os.Stderr, "herossh:", err)
		os.Exit(1)
	}

	if flag.NArg() > 0 {
		q := flag.Arg(0)
		if s, ok := st.Find(q); ok {
			if err := runSession(&s); err != nil {
				fmt.Fprintf(os.Stderr, "\r\n%s %v\r\n", icon("cross"), err)
				if *window {
					fmt.Fprint(os.Stderr, "\r\n  press Enter to close…")
					readLine()
				}
				os.Exit(1)
			}
			return
		}
		fmt.Fprintf(os.Stderr, "herossh: no session named %q\n", q)
		os.Exit(1)
	}

	defer setTermBG("")
	setTermTitle("HeroSSH - Manager")
	flt := &inputFilter{}
	prog := tea.NewProgram(newModel(st), tea.WithAltScreen(), tea.WithMouseAllMotion(), tea.WithFilter(flt.filter))
	flt.send = prog.Send
	_, err = prog.Run()
	cleanupTemps() // archives that were unpacked to look inside
	if err != nil {
		fmt.Fprintln(os.Stderr, "herossh:", err)
		os.Exit(1)
	}
}
