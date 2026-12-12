<div align="center">

# HeroSSH

**Быстрый SSH-менеджер для терминала со встроенным файловым менеджером SFTP / FTP.**
Windows · Linux

[English](../README.md) · [فارسی](README.fa.md) · [简体中文](README.zh-CN.md) · **Русский**

</div>

---

## Возможности

- **Менеджер сессий (TUI)** – список SSH-, FTP- и FTPS-сессий с управлением с клавиатуры и мышью, поиском, группами, темами и плавными переходами.
- **Окно терминала** – в Windows каждая сессия открывается в отдельном окне (WebView2 + xterm.js): truecolor, поиск, буфер обмена и мышь внутри удалённых программ (vim, tmux, htop и т. д.).
- **Двухпанельный файловый менеджер** – слева локальные файлы, справа SFTP / FTP / FTPS.
  - Перетаскивайте строки мышью из одной панели в другую, чтобы скопировать их.
  - Перетащите файлы из Проводника, WinRAR или 7-Zip на окно, чтобы загрузить их на сервер.
  - Открывайте `.zip` (а с помощью 7-Zip / WinRAR / bsdtar – `.rar`, `.7z`, `.tar.gz` и др.) в локальной панели и отправляйте отдельные файлы прямо на сервер.
  - Строка `..`, переход по пути, поиск по мере набора, история назад/вперёд, список дисков Windows.
  - Полоса передачи с общим прогрессом, скоростью и оставшимся временем.
- **Импорт** сессий из PuTTY, MobaXterm, конфигурации OpenSSH и Bitvise.
- **Аутентификация** – пароли, приватные ключи (OpenSSH и `.ppk`), ssh-agent.
- **Прокси** – SOCKS4/5, HTTP, системный прокси; для сессии или глобально.
- **Безопасность** – необязательное шифрование хранилища сессий, политика ключей хоста (`ask` / `accept-new` / `strict`).
- **MCP-сервер** – `herossh --mcp` предоставляет ИИ-ассистентам `list_sessions` (и `run_command`, если разрешить в настройках).

## Установка

### Установка одной командой

Нужны `git` и [Go](https://go.dev/dl/) (версия указана в `go.mod`). Скрипт хранит клон исходников в `~/.local/share/herossh/src` (Windows: `%LOCALAPPDATA%\HeroSSH\src`), собирает программу и добавляет `herossh` в `PATH`.

```bash
# Linux / macOS
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.sh | bash
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/TechnoRed2026/herossh/main/scripts/get.ps1 | iex
```

### Из клона

```bash
git clone https://github.com/TechnoRed2026/herossh.git
cd herossh

# Linux
./scripts/install.sh            # устанавливает в ~/.local/bin (--system – в /usr/local/bin)

# Windows
scripts\install.bat

# или собрать вручную
go build -trimpath -ldflags "-s -w" -o herossh ./cmd/herossh
```

Для значков используйте [Nerd Font](https://www.nerdfonts.com/) (`herossh font` проверит, установлен ли JetBrainsMono Nerd Font, и установит его без прав администратора) или запускайте с `--no-icons`.

## Обновление

```bash
herossh update            # git pull + rebuild + replace the installed binary
herossh update --deps     # also upgrade Go dependencies
```

Повторный запуск команды установки делает то же самое. Если исходники лежат в другом месте, задайте `HEROSSH_SRC`.

## Использование

```text
herossh                  открыть менеджер
herossh <имя|хост>       подключиться к сохранённой сессии
herossh update           получить свежие исходники, пересобрать и заменить программу
herossh --no-icons       ASCII-значки (без Nerd Font)
herossh --mcp            запуск как MCP-сервер (stdio)
herossh --version
```

Нажмите `?` в менеджере, чтобы увидеть все клавиши и жесты мыши.

| Где | Клавиши |
|-----|---------|
| Список сессий | `⏎` подключиться · `a` добавить · `e` изменить · `c` клонировать · `d` удалить · `f` файлы · `i` импорт · `s` настройки · `/` поиск · `q` выход |
| Файловый менеджер | `tab` сменить панель · `⏎` открыть · `⌫` вверх · `space` отметить · `c` копировать · `u` загрузить · `d` скачать · `/` найти · `p` перейти по пути · `m` создать папку · `R` переименовать · `del` удалить |

Все кнопки внизу экрана нажимаются мышью. Анимации можно отключить в **Settings → Animations**.

## О перетаскивании файлов

Терминалы Windows передают перетащенные файлы как набранные или вставленные пути, и HeroSSH их распознаёт. WinRAR и 7-Zip могут удалить временные файлы сразу после перетаскивания, поэтому HeroSSH держит файлы открытыми на время загрузки. Если перетаскивание из архиватора не сработало, откройте архив в локальной панели – этот способ работает всегда.

## Переменные окружения

| Переменная | Действие |
|------------|----------|
| `HEROSSH_NO_ICONS` | то же, что `--no-icons` |
| `HEROSSH_NO_WEBGL` | отключить WebGL-отрисовку в окне терминала |

## Структура проекта

```text
cmd/herossh/   Go source (package main) and web/ assets for the terminal window
scripts/       install, update and one-line get scripts
docs/          translated READMEs
```

(`cmd/herossh` – исходный код Go и ресурсы `web/`, `scripts` – скрипты установки и обновления, `docs` – переводы README.)

## Разработка

```bash
go vet ./...
go test ./...
```

Настройки хранятся в `settings.json`, сессии – в `sessions.json` в папке конфигурации HeroSSH.

## Участники

- [@TechnoRed2026](https://github.com/TechnoRed2026) – автор и мейнтейнер
- [Claude](https://claude.ai) (Anthropic) – ИИ-напарник по программированию: перетаскивание в файловом менеджере, просмотр архивов, навигация и анимации, скрипты установки/обновления, документация

## Лицензия

[MIT](../LICENSE) © 2026 TechnoRed2026. Встроенные xterm.js и его дополнения в `cmd/herossh/web/` – сторонний код под собственными (MIT) лицензиями.
