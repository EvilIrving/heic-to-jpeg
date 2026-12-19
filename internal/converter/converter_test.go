package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeGradientImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w-1)),
				G: uint8((y * 255) / max(1, h-1)),
				B: uint8(((x + y) * 127) / max(1, w+h-2)),
				A: 255,
			})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image, q int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func encodeGIF(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buf.Bytes()
}

func injectJPEGExifOrientation(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	if len(jpg) < 2 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		t.Fatalf("invalid jpeg header")
	}
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x002A))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8))
	// IFD0 with 1 entry: tag 0x0112 (Orientation), type 3 (SHORT), count 1, value orientation
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(1))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0112))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, orientation)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	var out bytes.Buffer
	out.Write(jpg[:2])
	out.Write([]byte{0xFF, 0xE1})
	_ = binary.Write(&out, binary.BigEndian, uint16(len(payload)+2))
	out.Write(payload)
	out.Write(jpg[2:])
	return out.Bytes()
}

func TestRealHEICFixtureConversion(t *testing.T) {
	fixture := filepath.Join("testdata", "sample.heic")
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read HEIC fixture: %v", err)
	}
	if !IsHEICData(raw) {
		t.Fatalf("expected IsHEICData=true for fixture")
	}

	// HEIC -> JPEG
	jpgRes := ConvertFile(fixture, Options{
		Format:            FormatJPEG,
		Quality:           90,
		GenerateThumbnail: true,
		ThumbnailSize:     48,
	})
	if jpgRes.Err != nil {
		t.Fatalf("HEIC -> JPEG failed: %v", jpgRes.Err)
	}
	if jpgRes.InputFormat != "heic" {
		t.Fatalf("InputFormat = %q, want heic", jpgRes.InputFormat)
	}
	if jpgRes.OutputName != "sample.jpg" {
		t.Fatalf("OutputName = %q, want sample.jpg", jpgRes.OutputName)
	}
	if jpgRes.Width != 64 || jpgRes.Height != 64 {
		t.Fatalf("dimensions = %dx%d, want 64x64", jpgRes.Width, jpgRes.Height)
	}
	if jpgRes.Thumbnail == nil || jpgRes.Thumbnail.Bounds().Dx() != 48 {
		t.Fatalf("unexpected thumbnail: %v", jpgRes.Thumbnail)
	}
	decodedJpg, fmtName, err := image.Decode(bytes.NewReader(jpgRes.Data))
	if err != nil || fmtName != "jpeg" {
		t.Fatalf("decode JPEG output: fmt=%q err=%v", fmtName, err)
	}
	if decodedJpg.Bounds().Dx() != 64 || decodedJpg.Bounds().Dy() != 64 {
		t.Fatalf("decoded JPEG dims = %v", decodedJpg.Bounds())
	}

	// HEIC -> PNG with resize
	pngRes := ConvertFile(fixture, Options{
		Format:       FormatPNG,
		MaxDimension: 32,
	})
	if pngRes.Err != nil {
		t.Fatalf("HEIC -> PNG failed: %v", pngRes.Err)
	}
	if pngRes.OutputName != "sample.png" {
		t.Fatalf("OutputName = %q, want sample.png", pngRes.OutputName)
	}
	if pngRes.Width != 32 || pngRes.Height != 32 {
		t.Fatalf("resized dims = %dx%d, want 32x32", pngRes.Width, pngRes.Height)
	}
	decodedPng, fmtName, err := image.Decode(bytes.NewReader(pngRes.Data))
	if err != nil || fmtName != "png" {
		t.Fatalf("decode PNG output: fmt=%q err=%v", fmtName, err)
	}
	if decodedPng.Bounds().Dx() != 32 || decodedPng.Bounds().Dy() != 32 {
		t.Fatalf("decoded PNG dims = %v", decodedPng.Bounds())
	}
}

func TestRasterFormatsAndQuality(t *testing.T) {
	img := makeGradientImage(160, 100)
	pngBytes := encodePNG(t, img)
	gifBytes := encodeGIF(t, img)

	lowQ := ConvertBytes(pngBytes, "photo.png", Options{Format: FormatJPEG, Quality: 25})
	highQ := ConvertBytes(pngBytes, "photo.png", Options{Format: FormatJPEG, Quality: 98})
	if lowQ.Err != nil || highQ.Err != nil {
		t.Fatalf("jpeg quality conversion failed: low=%v high=%v", lowQ.Err, highQ.Err)
	}
	if lowQ.ConvertedSize >= highQ.ConvertedSize {
		t.Fatalf("expected quality 25 (%d B) < quality 98 (%d B)", lowQ.ConvertedSize, highQ.ConvertedSize)
	}

	gifRes := ConvertBytes(gifBytes, "anim.gif", Options{Format: FormatPNG})
	if gifRes.Err != nil {
		t.Fatalf("GIF -> PNG failed: %v", gifRes.Err)
	}
	if gifRes.InputFormat != "gif" || gifRes.OutputName != "anim.png" {
		t.Fatalf("unexpected GIF result: format=%q out=%q", gifRes.InputFormat, gifRes.OutputName)
	}
}

func TestResizePreservesAspectAndDoesNotUpscale(t *testing.T) {
	wide := makeGradientImage(200, 100)
	resized := ResizeToFit(wide, 100)
	if resized.Bounds().Dx() != 100 || resized.Bounds().Dy() != 50 {
		t.Fatalf("wide resize = %v, want 100x50", resized.Bounds())
	}

	tall := makeGradientImage(80, 200)
	resizedTall := ResizeToFit(tall, 100)
	if resizedTall.Bounds().Dx() != 40 || resizedTall.Bounds().Dy() != 100 {
		t.Fatalf("tall resize = %v, want 40x100", resizedTall.Bounds())
	}

	noUpscale := ResizeToFit(wide, 500)
	if noUpscale.Bounds().Dx() != 200 || noUpscale.Bounds().Dy() != 100 {
		t.Fatalf("upscale guard failed = %v, want 200x100", noUpscale.Bounds())
	}
}

func TestJPEGExifOrientation(t *testing.T) {
	// 4x2 asymmetric image: top-left pixel is red, others are black.
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	rawJPG := encodeJPEG(t, src, 95)

	orientedJPG := injectJPEGExifOrientation(t, rawJPG, 6) // 90 deg CW -> becomes 2x4
	if got := ReadJPEGOrientation(orientedJPG); got != 6 {
		t.Fatalf("ReadJPEGOrientation = %d, want 6", got)
	}

	res := ConvertBytes(orientedJPG, "rot.jpg", Options{Format: FormatPNG})
	if res.Err != nil {
		t.Fatalf("oriented convert failed: %v", res.Err)
	}
	if res.Width != 2 || res.Height != 4 {
		t.Fatalf("oriented dims = %dx%d, want 2x4", res.Width, res.Height)
	}

	// Sanity check all orientations 1..8 on ApplyOrientation.
	for orient := 1; orient <= 8; orient++ {
		out := ApplyOrientation(src, orient)
		wantW, wantH := 4, 2
		if orient >= 5 {
			wantW, wantH = 2, 4
		}
		if out.Bounds().Dx() != wantW || out.Bounds().Dy() != wantH {
			t.Fatalf("orientation %d dims = %dx%d, want %dx%d", orient, out.Bounds().Dx(), out.Bounds().Dy(), wantW, wantH)
		}
	}
}

func TestBatchDirAndZipExport(t *testing.T) {
	tmp := t.TempDir()
	inDir := filepath.Join(tmp, "in")
	subDir := filepath.Join(inDir, "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Copy real HEIC fixture + write PNG + write duplicate basename in nested folder.
	heicData, err := os.ReadFile(filepath.Join("testdata", "sample.heic"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "photo.heic"), heicData, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "graphic.png"), encodePNG(t, makeGradientImage(90, 60)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "photo.png"), encodePNG(t, makeGradientImage(50, 50)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "ignore.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := CollectInputs(inDir)
	if err != nil {
		t.Fatalf("CollectInputs: %v", err)
	}
	if len(paths) != 3 {
		t.Fatalf("CollectInputs count = %d, want 3 (%v)", len(paths), paths)
	}

	progressCalls := 0
	results := ConvertBatch(context.Background(), paths, Options{
		Format:  FormatJPEG,
		Quality: 85,
		Workers: 2,
	}, func(done, total int, res Result) {
		progressCalls++
		if total != 3 {
			t.Errorf("progress total = %d, want 3", total)
		}
		if res.Err != nil {
			t.Errorf("item %s failed: %v", res.InputName, res.Err)
		}
	})
	if progressCalls != 3 {
		t.Fatalf("progress calls = %d, want 3", progressCalls)
	}

	// Directory export with duplicate basename resolution ("photo.jpg" and "photo (1).jpg").
	outDir := filepath.Join(tmp, "out")
	written, err := WriteToDir(results, outDir)
	if err != nil {
		t.Fatalf("WriteToDir: %v", err)
	}
	names := make(map[string]bool)
	for _, r := range written {
		if r.Err != nil || r.OutputPath == "" {
			t.Fatalf("written result invalid: %+v", r)
		}
		names[r.OutputName] = true
		if _, err := os.Stat(r.OutputPath); err != nil {
			t.Fatalf("missing output file %s: %v", r.OutputPath, err)
		}
	}
	if !names["photo.jpg"] || !names["photo (1).jpg"] || !names["graphic.jpg"] {
		t.Fatalf("unexpected written names: %v", names)
	}

	// ZIP export.
	zipPath := filepath.Join(tmp, "bundle.zip")
	if err := WriteZip(results, zipPath); err != nil {
		t.Fatalf("WriteZip: %v", err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 3 {
		t.Fatalf("zip entries = %d, want 3", len(zr.File))
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %s: %v", f.Name, err)
		}
		_, fmtName, err := image.Decode(rc)
		_ = rc.Close()
		if err != nil || fmtName != "jpeg" {
			t.Fatalf("zip entry %s invalid jpeg: fmt=%q err=%v", f.Name, fmtName, err)
		}
	}
}

func TestHelpers(t *testing.T) {
	if f, err := ParseFormat("JPG"); err != nil || f != FormatJPEG {
		t.Fatalf("ParseFormat(JPG) = %q, %v", f, err)
	}
	if f, err := ParseFormat("png"); err != nil || f != FormatPNG {
		t.Fatalf("ParseFormat(png) = %q, %v", f, err)
	}
	if _, err := ParseFormat("webp"); err == nil {
		t.Fatalf("expected error for unsupported format")
	}
	if got := FormatBytes(1536); got != "1.5 KB" {
		t.Fatalf("FormatBytes(1536) = %q", got)
	}
	r := Result{OriginalSize: 1000, ConvertedSize: 250}
	if got := r.SavingsRatio(); got != 75 {
		t.Fatalf("SavingsRatio = %v, want 75", got)
	}
}
