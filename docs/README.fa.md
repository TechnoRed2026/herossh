<div dir="rtl" align="right">

<div align="center">

# HeroSSH

**یک مدیر سریع SSH در ترمینال، همراه با مدیر فایل SFTP / FTP داخلی.**
ویندوز · لینوکس

[English](../README.md) · **فارسی** · [简体中文](README.zh-CN.md) · [Русский](README.ru.md)

</div>

---

## امکانات

- **مدیر نشست‌ها (TUI)** – فهرست نشست‌های SSH، FTP و FTPS با پشتیبانی از صفحه‌کلید و ماوس، جستجو، گروه‌بندی، تم و انیمیشن‌های نرم.
- **پنجرهٔ ترمینال** – در ویندوز هر نشست در پنجرهٔ جداگانه (WebView2 + xterm.js) باز می‌شود؛ با رنگ truecolor، جستجو، کلیپ‌بورد و پشتیبانی از ماوس در برنامه‌های راه دور (vim، tmux، htop و ...).
- **مدیر فایل دو پنجره‌ای** – سمت چپ سیستم محلی، سمت راست SFTP / FTP / FTPS.
  - ردیف‌ها را با ماوس از یک پنجره به پنجرهٔ دیگر بکشید تا کپی شوند.
  - فایل‌ها را از Explorer، WinRAR یا 7-Zip روی پنجره رها کنید تا آپلود شوند.
  - فایل‌های `.zip` (و با کمک 7-Zip / WinRAR / bsdtar فایل‌های `.rar`، `.7z`، `.tar.gz` و ...) را در پنجرهٔ محلی باز کنید و فایل‌های دلخواه را مستقیم به سرور بفرستید.
  - ردیف `..`، رفتن به مسیر دلخواه، جستجوی هم‌زمان با تایپ، تاریخچهٔ عقب/جلو و فهرست درایوهای ویندوز.
  - نوار انتقال با پیشرفت کل، سرعت و زمان باقی‌مانده.
- **درون‌ریزی** نشست‌ها از PuTTY، MobaXterm، پیکربندی OpenSSH و Bitvise.
- **احراز هویت** – رمز عبور، کلید خصوصی (OpenSSH و `.ppk`) و ssh-agent.
- **پروکسی** – SOCKS4/5، HTTP و پروکسی سیستم، برای هر نشست یا سراسری.
- **امنیت** – رمزگذاری اختیاری ذخیرهٔ نشست‌ها و سیاست کلید میزبان (`ask` / `accept-new` / `strict`).
- **سرور MCP** – دستور `herossh --mcp` ابزار `list_sessions` (و در صورت فعال‌کردن در تنظیمات، `run_command`) را در اختیار دستیارهای هوش مصنوعی می‌گذارد.

## نصب

### نصب با یک دستور

به `git` و [Go](https://go.dev/dl/) (نسخهٔ نوشته‌شده در `go.mod`) نیاز دارید. اسکریپت یک کپی از سورس را در `~/.local/share/herossh/src` (ویندوز: `%LOCALAPPDATA%\HeroSSH\src`) نگه می‌دارد، آن را می‌سازد و `herossh` را به `PATH` اضافه می‌کند.

</div>

```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex
```

<div dir="rtl" align="right">

### نصب از روی کلون

</div>

```bash
git clone https://github.com/TechnoRed2026/herossh.git
cd herossh

# Linux
./scripts/install.sh            # ~/.local/bin   (--system for /usr/local/bin)

# Windows
scripts\install.bat

# or build by hand
go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh
```

<div dir="rtl" align="right">

برای نمایش آیکون‌ها از یک [Nerd Font](https://www.nerdfonts.com/) استفاده کنید (دستور `herossh font` نصب بودن JetBrainsMono Nerd Font را بررسی و بدون نیاز به دسترسی ادمین نصب می‌کند) یا برنامه را با `--no-icons` اجرا کنید.

## به‌روزرسانی

</div>

```bash
herossh update            # git pull + rebuild + replace the installed binary
herossh update --deps     # also upgrade Go dependencies
```

<div dir="rtl" align="right">

اجرای دوبارهٔ دستور نصب یک‌خطی همین کار را انجام می‌دهد. اگر سورس جای دیگری است، `HEROSSH_SRC` را تنظیم کنید.

## استفاده

</div>

```text
herossh                  open the manager
herossh <name|host>      connect directly to a saved session
herossh update           pull the latest source, rebuild and replace this binary
herossh --no-icons       ASCII icons (no Nerd Font)
herossh --mcp            run as an MCP server (stdio)
herossh --version
```

<div dir="rtl" align="right">

داخل برنامه کلید `?` فهرست کامل کلیدها و حرکت‌های ماوس را نشان می‌دهد.

| بخش | کلیدها |
|-----|--------|
| فهرست نشست‌ها | `⏎` اتصال · `a` افزودن · `e` ویرایش · `c` کپی · `d` حذف · `f` فایل‌ها · `i` درون‌ریزی · `s` تنظیمات · `/` جستجو · `q` خروج |
| مدیر فایل | `tab` جابه‌جایی بین پنجره‌ها · `⏎` باز کردن · `⌫` بالا · `space` علامت‌گذاری · `c` کپی · `u` آپلود · `d` دانلود · `/` جستجو · `p` رفتن به مسیر · `m` ساخت پوشه · `R` تغییر نام · `del` حذف |

همهٔ دکمه‌های پایین صفحه با ماوس قابل کلیک هستند. انیمیشن‌ها را می‌توانید از **Settings ← Animations** خاموش کنید.

## رابط گرافیکی

```bash
herossh gui
```

مدیر SSH در یک پنجره: سرورها در نوار کناری، ترمینال‌ها در تب، اتصال سریع، مدیریت فایل دو‌پنله، ورود اطلاعات و تنظیمات (حالت روشن و تیره، تم ترمینال، رمز اصلی). کلید سرور جدید پیش از ذخیره به شما نشان داده می‌شود.

- **پیشنهاد دستور** هنگام تایپ در خط فرمان نمایش داده می‌شود؛ فلش راست اولین پیشنهاد را می‌گیرد و `Ctrl+Shift+Space` فهرست کامل را باز می‌کند. دستورها رمزنگاری‌شده روی کامپیوتر شما می‌مانند و در تنظیمات می‌توانید آن را خاموش کنید.
- **فایل‌های فشرده** در سمت کامپیوترِ مدیر فایل مثل پوشه باز می‌شوند: روی `.zip`، `.tar.gz`، `.7z` یا `.rar` دوبار کلیک کنید و از داخل آن آپلود کنید (برای 7z و rar باید 7-Zip یا WinRAR نصب باشد).
- **Ask AI** پنلی برای Claude، ChatGPT یا هر سرویس دیگر با API سازگار (مثل OpenRouter، DeepSeek یا Ollama) است. کلید API را همان‌جا وارد کنید و مدل را انتخاب کنید. کلید رمزنگاری می‌شود و فقط برای همان سرویس فرستاده می‌شود.
- **دستیار می‌تواند در ترمینال شما کار کند**. ابزارهای `check`، `sendcmd` و `receive` برای ترمینال باز هستند و `checkfile`، `editfile` و `removefile` برای فایل‌های همان سرور از طریق SFTP. آنچه در سرور می‌خواند برای سرویس‌دهنده‌ی شما فرستاده می‌شود. سه حالت اجازه وجود دارد:
  - **Ask** (پیش‌فرض): برای هر مرحله اجازه می‌گیرد.
  - **Auto**: خواندن فایل‌های معمولی و دستورهای فقط‌خواندنی خودکار انجام می‌شود؛ برای تغییرها اجازه می‌گیرد.
  - **Full**: هیچ‌وقت اجازه نمی‌گیرد. فقط روی سرورهایی استفاده کنید که اشتباه در آن‌ها به‌راحتی قابل جبران است.

  وقتی ترمینال رمز می‌خواهد یا شما چیزی تایپ کرده‌اید و هنوز اجرا نکرده‌اید، دستوری اجرا نمی‌کند. تغییر فایل‌ها تا وقتی HeroSSH باز است از داخل گفتگو قابل برگرداندن است.
- **به‌روزرسانی** در Settings است: نسخهٔ جدید را بررسی کنید، تغییرها را ببینید، نصب کنید و برنامه را از همان پنجره دوباره اجرا کنید.

در ویندوز پنجرهٔ مستقل است (WebView2) و با بستن آن انتقال‌های در حال اجرا متوقف می‌شوند. در لینوکس داخل مرورگر باز می‌شود؛ دستور `herossh gui` را باز نگه دارید و با Ctrl+C یا دکمهٔ **Quit** متوقفش کنید. فقط روی کامپیوتر خودتان گوش می‌دهد و نشانی آن یک کلید تصادفی دارد.

## نکته دربارهٔ رها کردن فایل

ترمینال‌های ویندوز فایل‌های رهاشده را به صورت مسیرِ تایپ‌شده یا چسبانده‌شده تحویل می‌دهند و HeroSSH آن‌ها را تشخیص می‌دهد. WinRAR و 7-Zip ممکن است فایل‌های موقت را بلافاصله پس از رها کردن پاک کنند؛ به همین دلیل HeroSSH تا پایان آپلود فایل‌ها را باز نگه می‌دارد. اگر رها کردن از یک برنامهٔ آرشیو جواب نداد، آرشیو را در پنجرهٔ محلی باز کنید؛ این روش همیشه کار می‌کند.

## متغیرهای محیطی

| متغیر | اثر |
|-------|-----|
| `HEROSSH_NO_ICONS` | معادل `--no-icons` |
| `HEROSSH_NO_WEBGL` | خاموش‌کردن رندر WebGL در پنجرهٔ ترمینال |

## ساختار پروژه

</div>

```text
cmd/herossh/   Go source (package main) and web/ assets for the terminal window
scripts/       install, update and one-line get scripts
docs/          translated READMEs
```

<div dir="rtl" align="right">

(`cmd/herossh` سورس Go و فایل‌های `web/`، `scripts` اسکریپت‌های نصب و به‌روزرسانی، `docs` ترجمهٔ README‌ها.)

## توسعه

</div>

```bash
go vet ./...
go test ./...
```

<div dir="rtl" align="right">

تنظیمات در `settings.json` و نشست‌ها در `sessions.json` داخل پوشهٔ پیکربندی HeroSSH ذخیره می‌شوند.

## مشارکت‌کنندگان

- [@TechnoRed2026](https://github.com/TechnoRed2026) – نویسنده و نگه‌دارندهٔ پروژه
- [Claude](https://claude.ai) (Anthropic) – هم‌برنامه‌نویس هوش مصنوعی: کشیدن و رها کردن در مدیر فایل، مرور آرشیو، ناوبری و انیمیشن، اسکریپت‌های نصب/به‌روزرسانی، مستندات

## مجوز

[MIT](../LICENSE) © 2026 TechnoRed2026. xterm.js و افزونه‌هایش داخل `cmd/herossh/web/` کد شخص ثالث و دارای مجوزهای خودشان (MIT) هستند.

</div>
