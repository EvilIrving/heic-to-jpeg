# Architecture

HEIC to JPEG is a native cross-platform desktop application and CLI tool written in pure Go on top of the [NSGo](https://nsgo.dev) v0.7.0 runtime and `nsgo-ui` component/agent ecosystem, accompanied by a self-contained static product website in `website/`.

## High-Level Layers

```
main.go
 ├── CLI mode (cli.go) ──────────────────────────► internal/converter
 └── Native GUI mode (app.go, locales/) ─────────► internal/converter
       ├── NSGo v0.7.0 (core, ui, desktop, icons/lucide)
       └── nsgo-ui (agent.Bridge, nsgoui, pkg/progress, pkg/toast)

website/ (GitHub Pages static product site)
 ├── index.html (bilingual EN / 简体中文 landing page + JSON-LD)
 ├── privacy.html (bilingual local-first privacy policy)
 ├── styles.css (light & dark theme tokens, zero external CDNs)
 └── assets/ (banner.png, icon.png)
```

## Package Breakdown

### `internal/converter`
Zero-CGO, platform-independent image decoding, transformation, encoding, and export engine:
- **`converter.go`**:
  - Decodes HEIC/HEIF (`.heic`, `.heif`, `.hif`) via `github.com/gen2brain/heic` (pure-Rust `heic` compiled to WebAssembly and executed via `wazero`, zero CGO on macOS, Windows, and Linux) alongside standard Go `image/jpeg`, `image/png`, and `image/gif`.
  - Encodes outputs to JPEG (`quality` 10–100, default 90) or lossless PNG.
  - Runs concurrent batch conversions in `ConvertBatch` with bounded worker concurrency, ordered results, context cancellation, and per-file progress callbacks.
  - Exports converted batches to a destination folder (`WriteToDir`), next to source files (`WriteBesideOriginals`, avoiding overwriting identical source paths), or bundled into a single `.zip` archive (`WriteZip` / `BuildZipBytes`).
  - Tracks exact input/output byte counts, output dimensions, optional RGBA preview thumbnails (`GenerateThumbnail`), and byte savings percentage (`SavingsRatio`).
- **`exif.go`**: Pure-Go JPEG APP1 EXIF orientation parser (`ReadJPEGOrientation`) and upright pixel transform (`ApplyOrientation`) covering orientations 1–8. HEIC orientation is applied natively during `gen2brain/heic` decode.
- **`resize.go`**: Pure-Go proportional downscaler (`ResizeToFit`) using area averaging for >2× downscaling (to prevent aliasing) and bilinear interpolation otherwise, without upscaling images smaller than `MaxDimension`.

### `main.go` & `cli.go`
Single binary supporting both interactive desktop GUI and scriptable CLI automation:
- `shouldRunCLI` inspects `os.Args[1:]` while ignoring `--nsgo-*` runtime flags.
- When CLI flags (`-in`, `-out`, `-format`, `-quality`, `-max-dim`, `-workers`, `-version`, `-h`) are passed, `runCLI` executes headless batch conversion and exits without initializing the window loop.
- Otherwise, `nsgo.Run(Root, ...)` starts the native desktop window.

### `app.go`
Reactive NSGo v0.7.0 + `nsgo-ui` desktop interface:
- **Reactive State**: All UI state lives in typed `core.Signal` values (`appState`) owned by the root `*core.Scope`. Heavy file collection, image decoding/encoding, and disk/ZIP writes execute on background goroutines using snapshots captured on the engine goroutine, posting state updates back through `cx.Post` and `cx.Batch`.
- **Agent Operability**: `agent.New(cx, agent.Options{})` and `bridge.RegisterMCP(cx)` are installed at the root. Logical areas are partitioned with `agent.Section` (`Toolbar`, `Settings`, `Actions`, `Queue`). The destructive `Clear Queue` button is wrapped in `agent.Confirm`, ensuring agents cannot wipe queued files without explicit approval.
- **Native Desktop Integration**:
  - `cx.PickFiles`, `cx.PickDirectories`, `cx.SaveFile` seeded with `desktop.UserDir` (`PicturesDir` / `DownloadsDir`).
  - `desktop.OnOpenFiles` and `core.View.OnFileDrop` handle Finder/Explorer opens and drag-and-drop intake.
  - `desktop.RevealFile` reveals exported outputs in the native file manager.
  - `desktop.SetTitle` tracks the active locale.
- **Theme & Localization**: Every color comes from `ui.ColorsOf(cx)` and `ui.TintsOf(cx)` inside `StyleFunc`, switching between Light and Dark via `cx.SetAppearance`. All user-facing copy lives in ICU MessageFormat catalogs under `locales/en.yaml` and `locales/zh-Hans.yaml`, compiled to `locales/catalog_gen.go` by `go tool nsgo i18n`.

### `website/` & `.github/workflows/`
- `website/` contains the standalone static product site (zero external dependencies) with bilingual EN / 简体中文 switching, Light / Dark support, Open Graph metadata, `SoftwareApplication` JSON-LD, and `privacy.html`.
- `.github/workflows/ci.yml` runs unit tests, 6-target `nsgo check`, headless `nsgo test`, and macOS arm64 bundle build on pushes and PRs.
- `.github/workflows/release.yml` builds all 6 desktop targets (`macos_arm64`, `macos_x64`, `windows_x64`, `windows_arm64`, `linux_x64`, `linux_arm64`) on `v*` tags and publishes artifacts to GitHub Releases.
- `.github/workflows/pages.yml` deploys `website/` to GitHub Pages on pushes to `main` and manual dispatch.

## Building from Source

Requires **Go 1.27.5+**. Prefix Go commands with `GOWORK=off` to avoid ambient workspace interference.

```sh
# Launch native desktop app with hot reload
GOWORK=off go tool nsgo dev

# Regenerate localization catalog after editing locales/*.yaml
GOWORK=off go tool nsgo i18n

# Run unit tests with race detector
GOWORK=off go test -race ./...

# Vet across all 6 desktop targets
GOWORK=off go tool nsgo check -target macos_arm64,macos_x64,windows_x64,windows_arm64,linux_x64,linux_arm64

# Run headless NSGo UI & agent-readiness contract tests
GOWORK=off go tool nsgo test ./...

# Build macOS arm64 app bundle into dist/
GOWORK=off go tool nsgo build -target macos_arm64 -skip-installers macos
```

## Verification Strategy

- **Unit tests (`internal/converter/converter_test.go`)**: Exercises real HEIC decoding against a committed 64×64 `.heic` fixture (`internal/converter/testdata/sample.heic`), JPEG/PNG/GIF re-encoding, quality curves, aspect-preserving resize, EXIF orientations 1–8, concurrent batch processing, duplicate filename deduplication, and ZIP export.
- **Headless GUI & Contract tests (`app_test.go`)**: Runs `nsgotest` with `contract.CheckPattern` (`PatternSwitch`, `PatternProgress`) and `contract.CheckAgentReady` (required labels, component kinds/states/actions, and `ConfirmSteps` for `Clear Queue`), plus end-to-end headless file pick -> convert -> ZIP export -> bilingual switch -> theme switch -> clear queue flows and CLI integration tests.
