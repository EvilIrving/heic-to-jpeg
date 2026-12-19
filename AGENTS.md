# AGENTS.md

Repository instructions for coding agents working on **HEIC to JPEG** (`github.com/EvilIrving/heic-to-jpeg`). `CLAUDE.md` symlinks here.

## Overview

Pure-Go cross-platform native desktop application and CLI tool for offline batch HEIC/HEIF, PNG, JPEG, and GIF conversion to JPEG or PNG, built with NSGo v0.7.0, `nsgo-ui`, and zero-CGO `github.com/gen2brain/heic`. A static bilingual product site lives under `website/` and deploys via GitHub Pages.

## Key Paths & Documentation Index

Every retained document in the repository is routed from this index:

- `main.go` — Dual-mode entrypoint (CLI dispatch vs. `nsgo.Run(Root)`).
- `cli.go` — Headless CLI flag parser and batch runner (`-in`, `-out`, `-format`, `-quality`, `-max-dim`, `-workers`, `-version`).
- `app.go` — Native NSGo v0.7.0 + `nsgo-ui` desktop UI, `agent.Bridge` + MCP registration, drag-and-drop, native pickers, and reactive batch queue.
- `app_test.go` — Headless `nsgotest` + `nsgo-ui/pkg/contract` tests and CLI integration tests.
- `internal/converter/` — Pure-Go HEIC/raster decoder (`gen2brain/heic` + stdlib), EXIF orientation normalizer (`exif.go`), proportional resizer (`resize.go`), concurrent worker pool, directory/beside-original/ZIP exporters, `testdata/sample.heic`, and unit tests.
- `locales/en.yaml`, `locales/zh-Hans.yaml` — Bilingual ICU MessageFormat catalogs compiled into `locales/catalog_gen.go` by `go tool nsgo i18n`.
- `nsgo.yaml` — App manifest (`me.evilirving.heictojpeg`, `2.0.0`, 6 desktop targets).
- `website/` — Static official product site (`website/index.html`, `website/privacy.html`, `website/styles.css`, `website/assets/banner.png`, `website/assets/icon.png`), deployed to GitHub Pages by `.github/workflows/pages.yml`.
- `.github/workflows/` — `ci.yml` (test, 6-target check, macOS build), `release.yml` (tagged 6-target release build), `pages.yml` (GitHub Pages deployment of `website/`).
- `README.md` / `README.zh-CN.md` — External user-facing English and Simplified Chinese documentation.
- `ARCHITECTURE.md` — System architecture, module boundaries, build-from-source commands, and verification strategy.
- `CHANGELOG.md` — Release history.
- `llms.txt` — Machine-readable repository index.

## Rules & Constraints

1. **Always prefix Go commands with `GOWORK=off`** to avoid ambient Go workspace interference.
2. **Zero CGO**: Never introduce CGO dependencies. All 6 desktop targets (`macos_arm64`, `macos_x64`, `windows_x64`, `windows_arm64`, `linux_x64`, `linux_arm64`) must compile with `CGO_ENABLED=0`.
3. **Engine Goroutine Discipline**: Never perform file I/O or image decoding/encoding on the NSGo engine goroutine. Capture signal snapshots with `GetUntracked()` before spawning goroutines and post UI updates back through `cx.Post` / `cx.Batch`.
4. **Agent-Ready UI**:
   - Use `nsgoui.*` wrappers (`nsgoui.Button`, `nsgoui.Select`, `nsgoui.Slider`, `nsgoui.Switch`) rather than bare `ui.*` for interactive controls.
   - Keep every control labeled (`Label` / `LabelFunc`) and scoped under an `agent.Section`.
   - Wrap destructive actions (such as Clear Queue) in `agent.Confirm`.
5. **Localization & Theming**:
   - Put all user-visible text in `locales/en.yaml` and `locales/zh-Hans.yaml`, then regenerate via `GOWORK=off go tool nsgo i18n`.
   - Read colors from `ui.ColorsOf(cx)` / `ui.TintsOf(cx)` inside `StyleFunc`; never hardcode theme surface/text hex colors.
6. **Two-Perspective Documentation Boundary**:
   - External user-facing files (`README.md`, `README.zh-CN.md`, `website/index.html`, `website/privacy.html`) are written strictly for everyday desktop users: never include internal framework/library jargon (`NSGo`, `nsgo-ui`, `Pure Go`, `Zero-CGO`, `WASM`, `libheif`, `gen2brain`, `agent.Bridge`, `MCP`, `nsgotest`), version/migration framing, or hype buzzwords.
   - Internal engineering details, build commands, and agent contracts belong in `AGENTS.md`, `ARCHITECTURE.md`, `CHANGELOG.md`, and `llms.txt`.
7. **Static Site Assets**: Keep `website/` self-contained with zero external CDN dependencies; keep `website/assets/banner.png` and `website/assets/icon.png` in sync with `assets/banner.png` and `assets/Icon.png`.
8. **Do not commit `dist/` or `.nsgo/`** (ignored in `.gitignore`).

## Mandatory Verification Commands

Run all checks before finishing any change:

```sh
GOWORK=off go test -race ./...
GOWORK=off go tool nsgo check -target macos_arm64,macos_x64,windows_x64,windows_arm64,linux_x64,linux_arm64
GOWORK=off go tool nsgo test ./...
GOWORK=off go tool nsgo build -target macos_arm64 -skip-installers macos
```
