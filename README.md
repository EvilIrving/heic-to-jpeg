<p align="center">
  <img src="assets/banner.png" alt="HEIC to JPEG" width="100%">
</p>

# HEIC to JPEG

[English](README.md) | [简体中文](README.zh-CN.md) | [Website](https://evilirving.github.io/heic-to-jpeg/) | [Download](https://github.com/EvilIrving/heic-to-jpeg/releases/latest)

Offline desktop photo converter for turning Apple `.heic` / `.heif` photos (plus PNG, JPEG, and GIF) into JPEG or PNG in batches on macOS, Windows, and Linux. Free and open source under the MIT License.

## Download

Get the latest desktop build for **macOS** (Apple Silicon and Intel), **Windows** (x64 and ARM64), or **Linux** (x64 and ARM64) from [GitHub Releases](https://github.com/EvilIrving/heic-to-jpeg/releases/latest).

## Features

- **100% Local & Offline**: Photos never leave your computer. No uploads, no account, no file limits, and no extra installs.
- **Flexible Output Controls**:
  - Export to **JPEG** (adjustable quality `10–100`, default `90`) or lossless **PNG**.
  - Optional proportional downscaling (`Original`, `4K (3840 px)`, `2048 px`, `Full HD (1920 px)`, `1280 px`) without upscaling smaller photos.
  - Automatic upright orientation so portrait and rotated photos export right-side up.
- **Batch Queue & Export**:
  - Drag and drop files or entire folders, track live conversion progress, view thumbnails, and compare before/after file sizes.
  - Export to a chosen folder, save directly beside each original photo, or bundle all converted photos into a single `.zip` archive.
- **Desktop Convenience**:
  - Reveal exported files directly in Finder or Explorer.
  - Switch between **English / 简体中文** and **Light / Dark** themes.
- **Built-in Command Line**: Run batch conversions from your terminal for scripts and folder automation.

## Command-Line Usage

Pass flags to the executable to run headless batch conversions without opening a window:

```sh
# Convert a single HEIC photo to JPEG (quality 90)
heic-to-jpeg -in photo.heic -out ./out -format jpeg -quality 90

# Convert an entire folder to lossless PNG and bundle into a ZIP archive
heic-to-jpeg -in ./vacation-photos -out ./vacation-png.zip -format png

# Downscale the long edge to 1920 px using 4 parallel workers
heic-to-jpeg -in ./photos -out ./web-ready -format jpeg -quality 85 -max-dim 1920 -workers 4
```

| Flag | Default | Description |
| --- | --- | --- |
| `-in` | *(required)* | Input image file or folder (`.heic`, `.heif`, `.hif`, `.jpg`, `.jpeg`, `.png`, `.gif`) |
| `-out` | input folder | Output folder or `.zip` archive path |
| `-format` | `jpeg` | Output format: `jpeg` or `png` |
| `-quality` | `90` | JPEG quality (`10–100`) |
| `-max-dim` | `0` | Maximum width or height in pixels (`0` keeps original size) |
| `-workers` | CPU count | Number of photos converted in parallel |
| `-version` | `false` | Print the app version and exit |

## Build from Source

Developers looking to build, test, or modify the project can see [ARCHITECTURE.md](ARCHITECTURE.md) for the codebase layout and build instructions.

## License

[MIT](LICENSE) © 2024–2026 EvilIrving
