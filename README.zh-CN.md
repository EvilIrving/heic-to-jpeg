<p align="center">
  <img src="assets/banner.png" alt="HEIC to JPEG" width="100%">
</p>

# HEIC to JPEG

[English](README.md) | [简体中文](README.zh-CN.md) | [官方网站](https://evilirving.github.io/heic-to-jpeg/) | [下载应用](https://github.com/EvilIrving/heic-to-jpeg/releases/latest)

完全离线的桌面照片转换工具，可在 macOS、Windows 和 Linux 上将 iPhone 拍摄的 `.heic` / `.heif` 照片（以及 PNG、JPEG、GIF）批量转换为 JPEG 或 PNG。免费使用，采用 MIT 开源协议。

## 下载

前往 [GitHub Releases](https://github.com/EvilIrving/heic-to-jpeg/releases/latest) 获取 **macOS**（Apple Silicon 与 Intel）、**Windows**（x64 与 ARM64）或 **Linux**（x64 与 ARM64）桌面版本。

## 功能说明

- **完全离线**：照片始终留在自己电脑里，不上传云端、不需要账号、没有张数限制，也不需要额外安装解码组件。
- **灵活的输出控制**：
  - 支持导出 **JPEG**（画质 `10–100` 可调，默认 `90`）或无损 **PNG**。
  - 可选等比缩小最大边长（原尺寸、`4K (3840 px)`、`2048 px`、`Full HD (1920 px)`、`1280 px`），不会把小图强行放大。
  - 自动校正拍摄方向，竖拍和旋转过的照片导出后保持正向。
- **批量处理与导出**：
  - 支持拖放单个文件或整个文件夹，实时查看转换进度、缩略图以及转换前后的文件大小变化。
  - 可导出到指定文件夹、直接保存在原图同目录，或合并打包为一个 `.zip` 压缩包。
- **桌面日常体验**：
  - 导出后可直接在访达或文件资源管理器中定位文件。
  - 支持 **简体中文 / English** 界面切换，以及 **浅色 / 深色** 主题切换。
- **内置命令行**：可在终端直接执行批量转换，适合脚本和批量整理相册。

## 命令行用法

在终端中向可执行文件传入参数，即可在不打开窗口的情况下批量转换：

```sh
# 将单张 HEIC 照片转为 JPEG（画质 90）
heic-to-jpeg -in photo.heic -out ./out -format jpeg -quality 90

# 将整个文件夹批量转为无损 PNG 并打包为 ZIP
heic-to-jpeg -in ./vacation-photos -out ./vacation-png.zip -format png

# 限制长边为 1920 px，同时处理 4 张照片
heic-to-jpeg -in ./photos -out ./web-ready -format jpeg -quality 85 -max-dim 1920 -workers 4
```

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-in` | *（必填）* | 输入图片文件或文件夹（`.heic`、`.heif`、`.hif`、`.jpg`、`.jpeg`、`.png`、`.gif`） |
| `-out` | 原图所在文件夹 | 输出文件夹路径或 `.zip` 压缩包路径 |
| `-format` | `jpeg` | 输出格式：`jpeg` 或 `png` |
| `-quality` | `90` | JPEG 画质（`10–100`） |
| `-max-dim` | `0` | 最大宽或高像素限制（`0` 保持原尺寸） |
| `-workers` | CPU 核心数 | 同时处理的照片数量 |
| `-version` | `false` | 输出当前版本号并退出 |

## 从源码构建

如需从源码编译、测试或修改项目，请参阅 [ARCHITECTURE.md](ARCHITECTURE.md)。

## 开源协议

[MIT](LICENSE) © 2024–2026 EvilIrving
