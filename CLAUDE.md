# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

- Build: `./build.sh` (outputs to `build/<goos>-<goarch>/go-print`). The `PLATFORMS` array at the top selects targets; it currently only builds `darwin/arm64`. Non-Windows builds use `CGO_ENABLED=1` (systray needs it); Windows uses `CGO_ENABLED=0` and `-H=windowsgui`.
- Windows icon/manifest: `rsrc -manifest main.manifest -o main.syso` before building.
- Live reload during development: `air` (`go install github.com/air-verse/air@latest`); dev artifacts land in `tmp/`.
- Dependencies: `go mod download && go mod tidy`. `go.mod` targets Go 1.20 (the last version supporting legacy Windows 7/8/Server 2012), so keep dependencies at versions that build with Go 1.20 (e.g. `gofrs/flock` v0.8.1, `kardianos/service` v1.2.3, `x/sys` v0.7.0) and avoid newer language/stdlib features. Verify with `GOTOOLCHAIN=go1.20.14 go build`.
- There are no tests or lint config in this repo.

## Architecture

A single `package main` Go app: a local HTTP print server that runs both as an OS service and as a tray app. It downloads a file from a URL and sends it to the OS print system.

**One binary, three roles** ([main.go](main.go)): after `bootstrap()` (logger, settings, PC info cache, download dir, cleanup worker):
- With a CLI arg (`install`, `uninstall`, `start`, `stop`, ...) → passed to `kardianos/service` `service.Control`.
- Non-interactive (launched by the service manager) → `s.Run()`, which calls `program.Start` ([service.go](service.go)) and starts the HTTP server.
- Interactive (user launches it) → tray UI via `systray`, guarded by a `.tray.lock` file lock next to the exe so only one tray runs. The tray does **not** host the server; it reconciles the service with `setting.RunAsService` and controls the service. On each run it registers itself as a per-user login item (`enableTrayAutostart` in [autostart_unix.go](autostart_unix.go) / [autostart_windows.go](autostart_windows.go)).

**Service control and privilege escalation**: the tray controls the service by re-invoking the exe with elevated privileges through `runAsAdmin` ([service.go](service.go) `controlService`). It is platform-specific: [windows.go](windows.go) (`ShellExecute runas`, wraps actions in `cmd.exe`), [unix.go](unix.go) (`osascript` on macOS, `pkexec` on Linux). The pseudo-actions `run` (install+start) and `autostart` (stop+uninstall+install+start) are expanded there. Service health is checked through the `/ping` endpoint (see [tray.go](tray.go)), not the service manager.

**HTTP server** ([server.go](server.go), [route.go](route.go), [middleware.go](middleware.go)): binds `setting.Host:Port` (default `127.0.0.1:9101`), falling back to saved settings if the requested bind fails. Routes: `/ping`, `/setting/` (HTML settings page, [setting.go](setting.go)), `/setting/update`, `/pc-info`, `/printer-info` ([info.go](info.go)), `/print`. All wrapped with CORS + request logging middleware.

**Printing** ([print.go](print.go)): `/print` takes params (`requestParam` in [utils.go](utils.go) merges query/body), downloads `file_url` into `downloads/<yyyy>/<mm>/<dd>/` next to the exe, builds a shell command, runs it (`cmd /C` on Windows, `sh -c` elsewhere), then optionally deletes the file and POSTs a result to `callback_url`. The app builds no command itself: the request must carry `print_command` (`{file}` = downloaded path) with a valid signature ([signature.go](signature.go)); it runs with the app directory as working directory. The bundled Windows binaries (SumatraPDF, Ghostscript) live in `bin/` and are the only things un-ignored there.

**State on disk** — all relative to the executable's directory (`baseDir()`), not the CWD: `setting.json` (git-ignored; persisted by `saveSetting`), `logs/`, `downloads/`, `.tray.lock`. Old downloads/logs are pruned by a background worker per `log_retention_days`.
