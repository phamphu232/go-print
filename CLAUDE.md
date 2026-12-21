# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

- Build: `./build.sh` (outputs to `build/<goos>-<goarch>/GoPrint`). The `PLATFORMS` array at the top selects targets; it currently only builds `darwin/arm64`. Non-Windows builds use `CGO_ENABLED=1` (systray needs it); Windows uses `CGO_ENABLED=0` and `-H=windowsgui`.
- Windows icon/manifest: `rsrc -manifest main.manifest -o main.syso` before building.
- Live reload during development: `air` (`go install github.com/air-verse/air@latest`); dev artifacts land in `tmp/`.
- Dependencies: `go mod download && go mod tidy`. `go.mod` targets Go 1.20 (the last version supporting legacy Windows 7/8/Server 2012), so keep dependencies at versions that build with Go 1.20 (e.g. `gofrs/flock` v0.8.1, `kardianos/service` v1.2.3, `x/sys` v0.7.0) and avoid newer language/stdlib features. Verify with `GOTOOLCHAIN=go1.20.14 go build`.
- There are no tests or lint config in this repo.

## Architecture

A single `package main` Go app: a local HTTP print server that runs both as an OS service and as a tray app. It downloads a file from a URL and sends it to the OS print system.

**One binary, three roles** ([main.go](main.go)): after `bootstrap()` (logger, settings, PC info cache, download dir, cleanup worker):
- With a CLI arg (`install`, `uninstall`, `start`, `stop`, ...) → passed to `kardianos/service` `service.Control`.
- Non-interactive (launched by the service manager) → `s.Run()`, which calls `program.Start` ([service.go](service.go)) and starts the HTTP server.
- Interactive (user launches it) → tray UI via `systray`, guarded by a `.tray.lock` file lock next to the exe so only one tray runs. The tray does **not** host the server.

**Service control (daemon + unprivileged client, like a VPN client)** ([control.go](control.go)): the service is installed once and always runs; printing is an in-memory on/off state (`printingEnabled`, initialised from `setting.RunAtStartup` at service start). While off, `pausableMiddleware` answers 503 on `/ping`, `/print`, `/pc-info`, `/printer-info`. The tray switches it with `POST /control/enable|disable|restart` and reads `GET /control/status` — no admin rights. These routes accept only loopback, non-browser (no `Origin`) requests, get no CORS headers, and mutations need the `X-Control-Token` header matching `.control-token` (regenerated next to the exe on each service start, world-readable). Only when the service does not answer (`stateDown`: not installed/stopped/old build) does the tray elevate via `runAsAdmin` ([service.go](service.go) `controlService("run")` = stop+uninstall+install+start), platform-specific in [windows.go](windows.go) (`ShellExecute runas`) and [unix.go](unix.go) (`osascript`/`pkexec`). Exiting the tray leaves the service running.

**HTTP server** ([server.go](server.go), [route.go](route.go), [middleware.go](middleware.go)): binds `setting.Host:Port` (default `127.0.0.1:9101`), falling back to saved settings if the requested bind fails. Routes: `/ping`, `/setting/` (HTML settings page, [setting.go](setting.go)), `/setting/update`, `/pc-info`, `/printer-info` ([info.go](info.go)), `/print`. All wrapped with CORS + request logging middleware.

**Printing** ([print.go](print.go)): `/print` takes params (`requestParam` in [utils.go](utils.go) merges query/body), downloads `file_url` into `downloads/<yyyy>/<mm>/<dd>/` next to the exe, builds a shell command, runs it (`cmd /C` on Windows, `sh -c` elsewhere), then optionally deletes the file and POSTs a result to `callback_url`. Command selection: request `print_command` wins; otherwise Windows uses SumatraPDF or Ghostscript (request `print_processor` overrides `setting.PrintProcessor`); other OSes use CUPS. The bundled Windows binaries (SumatraPDF, Ghostscript) live in `bin/` and are the only things un-ignored there.

**State on disk** — all relative to the executable's directory (`baseDir()`), not the CWD: `setting.json` (git-ignored; persisted by `saveSetting`), `logs/`, `downloads/`, `.tray.lock`, `.control-token`. Old downloads/logs are pruned by a background worker per `log_retention_days`.

`update.go` (`handleUpdate`) is an unimplemented auto-update stub.
