<div align="center">

# HeroSSH

**快速的终端 SSH 管理器，内置 SFTP / FTP 文件管理器。**
Windows · Linux

[English](../README.md) · [فارسی](README.fa.md) · **简体中文** · [Русский](README.ru.md)

</div>

---

## 功能

- **会话管理器（TUI）**：键盘与鼠标均可操作的 SSH、FTP、FTPS 会话列表，支持搜索、分组、主题和流畅的过渡动画。
- **终端窗口**：在 Windows 上，每个会话在独立窗口中打开（WebView2 + xterm.js），支持真彩色、搜索、剪贴板，以及在远程程序（vim、tmux、htop 等）中使用鼠标。
- **双栏文件管理器**：左侧为本地，右侧为 SFTP / FTP / FTPS。
  - 用鼠标把行从一个窗格拖到另一个窗格即可复制。
  - 把文件从资源管理器、WinRAR 或 7-Zip 拖放到窗口上即可上传。
  - 在本地窗格中打开 `.zip`（借助 7-Zip / WinRAR / bsdtar 还可打开 `.rar`、`.7z`、`.tar.gz` 等），并把其中的单个文件直接发送到服务器。
  - `..` 行、跳转到路径、边输入边查找、前进/后退历史、Windows 盘符列表。
  - 传输进度条显示总进度、速度和剩余时间。
- **导入**：可从 PuTTY、MobaXterm、OpenSSH 配置和 Bitvise 导入会话。
- **认证**：密码、私钥（OpenSSH 与 `.ppk`）、ssh-agent。
- **代理**：SOCKS4/5、HTTP、系统代理，可按会话或全局设置。
- **安全**：可选的会话库加密，主机密钥策略（`ask` / `accept-new` / `strict`）。
- **MCP 服务器**：`herossh --mcp` 向 AI 助手提供 `list_sessions`（在设置中允许后还有 `run_command`）。

## 安装

### 一行命令安装

需要 `git` 和 [Go](https://go.dev/dl/)（版本见 `go.mod`）。脚本会把源码克隆到 `~/.local/share/herossh/src`（Windows：`%LOCALAPPDATA%\HeroSSH\src`），编译后把 `herossh` 放入 `PATH`。

```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex
```

### 从克隆安装

```bash
git clone https://github.com/TechnoRed2026/herossh.git
cd herossh

# Linux
./scripts/install.sh            # 安装到 ~/.local/bin（--system 安装到 /usr/local/bin）

# Windows
scripts\install.bat

# 或手动构建
go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh
```

要显示图标，请使用 [Nerd Font](https://www.nerdfonts.com/)（运行 `herossh font` 会检查并自动安装 JetBrainsMono Nerd Font，无需管理员权限），或使用 `--no-icons` 运行。

## 更新

```bash
herossh update            # git pull + rebuild + replace the installed binary
herossh update --deps     # also upgrade Go dependencies
```

再次运行上面的一行安装命令效果相同。如果源码在其他位置，请设置 `HEROSSH_SRC`。

## 使用

```text
herossh                  打开管理器
herossh <名称|主机>       直接连接已保存的会话
herossh update           拉取最新源码、重新构建并替换当前程序
herossh --no-icons       使用 ASCII 图标（无需 Nerd Font）
herossh --mcp            作为 MCP 服务器运行（stdio）
herossh --version
```

在管理器中按 `?` 查看全部按键和鼠标操作。

| 位置 | 按键 |
|------|------|
| 会话列表 | `⏎` 连接 · `a` 添加 · `e` 编辑 · `c` 克隆 · `d` 删除 · `f` 文件 · `i` 导入 · `s` 设置 · `/` 搜索 · `q` 退出 |
| 文件管理器 | `tab` 切换窗格 · `⏎` 打开 · `⌫` 上一级 · `space` 标记 · `c` 复制 · `u` 上传 · `d` 下载 · `/` 查找 · `p` 跳转路径 · `m` 新建文件夹 · `R` 重命名 · `del` 删除 |

底部的每个按钮都可以点击。动画可在 **设置 → Animations** 中关闭。

## 图形界面

```bash
herossh gui
```

窗口版 SSH 管理器：侧边栏服务器列表、标签页终端、快速连接、双栏文件管理器、导入与设置（浅色和深色模式、终端主题、主密码）。保存新的服务器密钥前会先向你显示。

- **命令建议**：在命令行输入时显示，按右方向键采用第一条，`Ctrl+Shift+Space` 打开完整列表。输入过的命令加密保存在本机，可在设置中关闭。
- **拖放文件和文件夹**：从资源管理器拖到服务器一侧即可上传，文件夹连同其中所有内容一起上传。
- **压缩包**在文件管理器的本机一侧可以像文件夹一样打开：双击 `.zip`、`.tar.gz`、`.7z` 或 `.rar`，直接从里面上传（7z 和 rar 需要安装 7-Zip 或 WinRAR）。
- **复制和粘贴**：`Ctrl+C` 复制选中的文字（未选中时仍然是中断程序），`Ctrl+V` 粘贴，右键复制或粘贴。在接管鼠标的程序中（Codex、tmux、opencode），按住 `Shift` 拖动，松开鼠标即复制。可在 Settings > Terminal window 中修改。
- **服务器监控**：显示在每个终端下方，包括 CPU、内存、磁盘、网速、运行时间、登录用户等，另有详情面板（图表、进程、网卡）。在 Settings > Server monitor 中选择显示哪些项目、顺序和读取间隔。仅支持 Linux 服务器，服务器上无需安装任何东西。
- **Ask AI** 侧边面板：支持 Claude、ChatGPT，或任何兼容其 API 的服务（OpenRouter、DeepSeek、Ollama 等）。在面板中填入 API 密钥并选择模型。密钥加密保存，只发送给该服务。
- **助手可以在你的终端里操作**。`check`、`sendcmd`、`receive` 用于当前打开的终端标签页，`checkfile`、`editfile`、`removefile` 通过 SFTP 处理该服务器上的文件。它读到的内容会发送给你的服务商。权限有三种模式：
  - **Ask**（默认）：每一步都先征求同意。
  - **Auto**：读取普通文件和只读命令直接执行，修改操作需要同意。
  - **Full**：从不询问。只在出错容易修复的服务器上使用。

  当终端正在要求输入密码，或你已输入但尚未执行内容时，它不会运行命令。在 HeroSSH 关闭之前，可以在对话中撤销它对文件的修改。
- **更新**在 Settings 中：检查新版本、查看改动、安装并在窗口内重启。

在 Windows 上它是独立窗口（WebView2），关闭窗口会停止正在进行的传输。在 Linux 上它在浏览器中打开；请保持 `herossh gui` 命令运行，用 Ctrl+C 或 **Quit** 按钮停止。它只监听本机，网址中带有随机密钥。

## 关于拖放文件

Windows 终端会把拖入的文件作为键入或粘贴的路径传给程序，HeroSSH 能识别它们。WinRAR 和 7-Zip 可能在拖放后立刻删除临时文件，因此 HeroSSH 在上传期间会保持这些文件处于打开状态。如果从压缩软件拖放失败，请改为在本地窗格中打开该压缩包，这种方式始终可靠。

## 环境变量

| 变量 | 作用 |
|------|------|
| `HEROSSH_NO_ICONS` | 等同于 `--no-icons` |
| `HEROSSH_NO_WEBGL` | 关闭终端窗口的 WebGL 渲染 |

## 项目结构

```text
cmd/herossh/   Go source (package main) and web/ assets for the terminal window
scripts/       install, update and one-line get scripts
docs/          translated READMEs
```

（`cmd/herossh` 为 Go 源码与 `web/` 资源，`scripts` 为安装与更新脚本，`docs` 为翻译版 README。）

## 开发

```bash
go vet ./...
go test ./...
```

设置保存在 HeroSSH 配置文件夹中的 `settings.json`，会话保存在 `sessions.json`。

## 贡献者

- [@TechnoRed2026](https://github.com/TechnoRed2026) – 作者与维护者
- [Claude](https://claude.ai)（Anthropic）– AI 结对编程：文件管理器拖放、压缩包浏览、导航与动画、安装/更新脚本、文档

## 许可证

[MIT](../LICENSE) © 2026 TechnoRed2026。`cmd/herossh/web/` 中自带的 xterm.js 及其插件是第三方代码，遵循各自的（MIT）许可证。
