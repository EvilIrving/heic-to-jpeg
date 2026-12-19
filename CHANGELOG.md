# Changelog

All notable changes to **HEIC to JPEG** are documented in this file.

## [2.0.0] - 2026-12-19

### Added
- **Pure-Go Zero-CGO Converter (`internal/converter`)**:
  - Cross-platform HEIC/HEIF decoding via `github.com/gen2brain/heic` (wazero WASM, zero CGO on macOS, Windows, and Linux) alongside JPEG, PNG, and GIF inputs.
  - JPEG quality control (`10–100`, default `90`) and lossless PNG output.
  - Optional proportional downscaling (`MaxDimension`) and pure-Go JPEG EXIF orientation normalization (orientations 1–8).
  - Bounded concurrent worker pool (`ConvertBatch`) with live progress callbacks, exact before/after byte sizes, and savings ratios.
  - Multiple export modes: destination folder, write beside originals (preserving source filenames without overwriting), or single `.zip` archive bundle.
- **Native Desktop GUI (`app.go`)**:
  - Built with NSGo v0.7.0 + `nsgo-ui` (`agent.Bridge` + MCP registration, `agent.Section`, `agent.Confirm` on Clear Queue, `nsgoui.Button`, `nsgoui.Select`, `nsgoui.Slider`, `nsgoui.Switch`, `pkg/progress`, `pkg/toast`, and `icons/lucide`).
  - Native desktop file/folder/save pickers, drag-and-drop intake, Finder/Explorer reveal, live batch queue with decoded thumbnails and size-savings metrics.
  - Instant bilingual EN / 简体中文 switching via ICU MessageFormat catalogs (`locales/en.yaml`, `locales/zh-Hans.yaml`) and Light / Dark theme toggle.
- **Headless CLI Mode (`cli.go`)**:
  - Single binary supports scriptable batch conversion (`-in`, `-out`, `-format`, `-quality`, `-max-dim`, `-workers`, `-version`).
- **Official Static Website (`website/`)**:
  - Self-contained bilingual EN / 简体中文 product site (`website/index.html`, `website/privacy.html`, `website/styles.css`) with Light / Dark themes, Open Graph metadata, `SoftwareApplication` JSON-LD, and GitHub Pages deployment (`.github/workflows/pages.yml`).
- **CI, Releases & Automated Verification**:
  - Added GitHub Actions workflows (`.github/workflows/ci.yml`, `.github/workflows/release.yml`) using `nsgo-dev/setup-nsgo` for all 6 desktop targets (`macos_arm64`, `macos_x64`, `windows_x64`, `windows_arm64`, `linux_x64`, `linux_arm64`).
  - Added unit tests with a real `.heic` fixture, headless `nsgotest` workflow tests, and `nsgo-ui/pkg/contract` accessibility and agent-readiness verification.
