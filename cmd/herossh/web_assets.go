package main

import _ "embed"

// The terminal (xterm.js) is used by the SSH window on Windows and by the graphical manager.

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

//go:embed icon/herossh.ico
var iconICO []byte

//go:embed icon/herossh.png
var iconPNG []byte
