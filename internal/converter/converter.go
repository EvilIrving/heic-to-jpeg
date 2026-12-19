// Package converter provides pure-Go, cross-platform HEIC/HEIF and raster image
// conversion to JPEG or PNG with concurrent batch processing and ZIP bundling.
package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/gen2brain/heic"
)

// Format identifies the target output image encoding.
type Format string

const (
	FormatJPEG Format = "jpeg"
	FormatPNG  Format = "png"
)

// DefaultQuality is the default JPEG encoding quality (10-100).
const DefaultQuality = 90

// MinQuality and MaxQuality bound JPEG encoding quality.
const (
	MinQuality = 10
	MaxQuality = 100
)

// Extension returns the canonical file extension including leading dot.
func (f Format) Extension() string {
	switch f {
	case FormatPNG:
		return ".png"
	default:
		return ".jpg"
	}
}

// MIME returns the standard MIME type for f.
func (f Format) MIME() string {
	switch f {
	case FormatPNG:
		return "image/png"
	default:
		return "image/jpeg"
	}
}

// ParseFormat normalizes a user-supplied format string ("jpg", "jpeg", "png").
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "jpg", "jpeg", "image/jpeg":
		return FormatJPEG, nil
	case "png", "image/png":
		return FormatPNG, nil
	default:
		return "", fmt.Errorf("unsupported output format %q (expected jpeg or png)", s)
	}
}

// Options configures image conversion.
type Options struct {
	Format            Format
	Quality           int // 10..100 for JPEG; 0 uses DefaultQuality
	MaxDimension      int // 0 keeps original dimensions
	Workers           int // 0 uses runtime.NumCPU()
	GenerateThumbnail bool
	ThumbnailSize     int // defaults to 96 when GenerateThumbnail is true
}

func (o Options) normalized() Options {
	if o.Format == "" {
		o.Format = FormatJPEG
	}
	if o.Quality == 0 {
		o.Quality = DefaultQuality
	}
	if o.Quality < MinQuality {
		o.Quality = MinQuality
	}
	if o.Quality > MaxQuality {
		o.Quality = MaxQuality
	}
	if o.MaxDimension < 0 {
		o.MaxDimension = 0
	}
	if o.Workers <= 0 {
		o.Workers = max(1, runtime.NumCPU())
	}
	if o.GenerateThumbnail && o.ThumbnailSize <= 0 {
		o.ThumbnailSize = 96
	}
	return o
}

// Result holds the outcome and metrics for a single converted image.
type Result struct {
	InputPath     string
	InputName     string
	OutputName    string
	OutputPath    string
	InputFormat   string
	OutputFormat  Format
	OriginalSize  int64
	ConvertedSize int64
	Width         int
	Height        int
	Data          []byte
	Thumbnail     *image.RGBA
	Err           error
}

// SavingsRatio returns the percentage reduction from OriginalSize to ConvertedSize.
// Positive means smaller output; negative means larger output.
func (r Result) SavingsRatio() float64 {
	if r.OriginalSize <= 0 || r.ConvertedSize <= 0 {
		return 0
	}
	return (float64(r.OriginalSize-r.ConvertedSize) / float64(r.OriginalSize)) * 100
}

// SupportedExtensions lists file extensions recognized for batch conversion.
var SupportedExtensions = []string{".heic", ".heif", ".hif", ".jpg", ".jpeg", ".png", ".gif"}

// IsSupportedFile reports whether path has a supported image extension.
func IsSupportedFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	for _, allowed := range SupportedExtensions {
		if ext == allowed {
			return true
		}
	}
	return false
}

// OutputFileName replaces the input filename extension with format's extension.
func OutputFileName(name string, format Format) string {
	base := filepath.Base(name)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem = "image"
	}
	return stem + format.Extension()
}

// CollectInputs gathers supported image files from a single file or directory path.
func CollectInputs(inputPath string) ([]string, error) {
	info, err := os.Stat(inputPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{inputPath}, nil
	}

	var files []string
	err = filepath.WalkDir(inputPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != inputPath && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if IsSupportedFile(p) {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// IsHEICData detects ISO BMFF HEIC/HEIF file signatures.
func IsHEICData(data []byte) bool {
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		return false
	}
	brand := string(data[8:12])
	switch brand {
	case "heic", "heix", "hevc", "hevx", "heim", "heis", "hevm", "hevs", "mif1", "msf1":
		return true
	}
	// Check compatible brands inside the ftyp box.
	boxSize := int(data[0])<<24 | int(data[1])<<16 | int(data[2])<<8 | int(data[3])
	if boxSize > len(data) || boxSize < 16 {
		boxSize = min(len(data), 64)
	}
	for off := 16; off+4 <= boxSize; off += 4 {
		switch string(data[off : off+4]) {
		case "heic", "heix", "hevc", "hevx", "heim", "heis", "hevm", "hevs":
			return true
		}
	}
	return false
}

// DecodeBytes decodes HEIC/HEIF, JPEG, PNG, or GIF image data and applies EXIF orientation.
func DecodeBytes(data []byte) (image.Image, string, error) {
	if len(data) == 0 {
		return nil, "", errors.New("empty image input")
	}

	if IsHEICData(data) {
		img, err := heic.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, "heic", fmt.Errorf("decode HEIC: %w", err)
		}
		// gen2brain/heic already applies EXIF orientation during decode.
		return img, "heic", nil
	}

	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// Fallback to direct HEIC decode for edge-case HEIF containers.
		if heicImg, heicErr := heic.Decode(bytes.NewReader(data)); heicErr == nil {
			return heicImg, "heic", nil
		}
		return nil, format, fmt.Errorf("decode image: %w", err)
	}

	if format == "jpeg" {
		if orient := ReadJPEGOrientation(data); orient > 1 {
			img = ApplyOrientation(img, orient)
		}
	}
	return img, format, nil
}

// ConvertBytes decodes raw image bytes and encodes them according to opts.
func ConvertBytes(data []byte, inputName string, opts Options) Result {
	opts = opts.normalized()
	res := Result{
		InputName:    filepath.Base(inputName),
		OutputName:   OutputFileName(inputName, opts.Format),
		OutputFormat: opts.Format,
		OriginalSize: int64(len(data)),
	}

	img, srcFmt, err := DecodeBytes(data)
	if err != nil {
		res.Err = err
		return res
	}
	res.InputFormat = srcFmt

	if opts.MaxDimension > 0 {
		img = ResizeToFit(img, opts.MaxDimension)
	}
	b := img.Bounds()
	res.Width = b.Dx()
	res.Height = b.Dy()

	if opts.GenerateThumbnail {
		res.Thumbnail = ResizeToFit(img, opts.ThumbnailSize)
	}

	var buf bytes.Buffer
	switch opts.Format {
	case FormatPNG:
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, img); err != nil {
			res.Err = fmt.Errorf("encode PNG: %w", err)
			return res
		}
	default:
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: opts.Quality}); err != nil {
			res.Err = fmt.Errorf("encode JPEG: %w", err)
			return res
		}
	}

	res.Data = buf.Bytes()
	res.ConvertedSize = int64(len(res.Data))
	return res
}

// ConvertFile reads inputPath from disk and converts it according to opts.
func ConvertFile(inputPath string, opts Options) Result {
	data, err := os.ReadFile(inputPath)
	if err != nil {
		opts = opts.normalized()
		return Result{
			InputPath:    inputPath,
			InputName:    filepath.Base(inputPath),
			OutputName:   OutputFileName(inputPath, opts.Format),
			OutputFormat: opts.Format,
			Err:          err,
		}
	}
	res := ConvertBytes(data, filepath.Base(inputPath), opts)
	res.InputPath = inputPath
	return res
}

// ConvertReader reads all bytes from r and converts them according to opts.
func ConvertReader(r io.Reader, inputName string, opts Options) Result {
	data, err := io.ReadAll(r)
	if err != nil {
		opts = opts.normalized()
		return Result{
			InputName:    filepath.Base(inputName),
			OutputName:   OutputFileName(inputName, opts.Format),
			OutputFormat: opts.Format,
			Err:          err,
		}
	}
	return ConvertBytes(data, inputName, opts)
}

// ConvertBatch converts all paths concurrently using a bounded worker pool.
// Results preserve the order of paths. onProgress is called after each file finishes.
func ConvertBatch(ctx context.Context, paths []string, opts Options, onProgress func(done, total int, res Result)) []Result {
	opts = opts.normalized()
	total := len(paths)
	results := make([]Result, total)
	if total == 0 {
		return results
	}

	workers := min(opts.Workers, total)
	type job struct {
		index int
		path  string
	}
	jobs := make(chan job, total)
	for i, p := range paths {
		jobs <- job{index: i, path: p}
	}
	close(jobs)

	var completed atomic.Int64
	var cbMu sync.Mutex
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if err := ctx.Err(); err != nil {
					res := Result{
						InputPath:    j.path,
						InputName:    filepath.Base(j.path),
						OutputName:   OutputFileName(j.path, opts.Format),
						OutputFormat: opts.Format,
						Err:          err,
					}
					results[j.index] = res
					done := int(completed.Add(1))
					if onProgress != nil {
						cbMu.Lock()
						onProgress(done, total, res)
						cbMu.Unlock()
					}
					continue
				}
				res := ConvertFile(j.path, opts)
				results[j.index] = res
				done := int(completed.Add(1))
				if onProgress != nil {
					cbMu.Lock()
					onProgress(done, total, res)
					cbMu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return results
}

// WriteToDir writes all successful conversion results into outDir, resolving duplicate names.
func WriteToDir(results []Result, outDir string) ([]Result, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	used := make(map[string]int, len(results))
	out := make([]Result, len(results))
	for i, r := range results {
		out[i] = r
		if r.Err != nil || len(r.Data) == 0 {
			continue
		}
		name := uniqueName(r.OutputName, used)
		dstPath := filepath.Join(outDir, name)
		if err := os.WriteFile(dstPath, r.Data, 0o644); err != nil {
			out[i].Err = err
			continue
		}
		out[i].OutputName = name
		out[i].OutputPath = dstPath
	}
	return out, nil
}

// WriteBesideOriginals writes each successful result into the same directory as its InputPath.
func WriteBesideOriginals(results []Result) ([]Result, error) {
	usedPerDir := make(map[string]map[string]int)
	out := make([]Result, len(results))
	var firstErr error
	for i, r := range results {
		out[i] = r
		if r.Err != nil || len(r.Data) == 0 || r.InputPath == "" {
			continue
		}
		dir := filepath.Dir(r.InputPath)
		used, ok := usedPerDir[dir]
		if !ok {
			used = make(map[string]int)
			usedPerDir[dir] = used
		}
		name := uniqueName(r.OutputName, used)
		dstPath := filepath.Join(dir, name)
		// Avoid overwriting an identical source file path (e.g. JPEG -> JPEG).
		if samePath(dstPath, r.InputPath) {
			ext := filepath.Ext(name)
			stem := strings.TrimSuffix(name, ext)
			name = uniqueName(stem+"-converted"+ext, used)
			dstPath = filepath.Join(dir, name)
		}
		if err := os.WriteFile(dstPath, r.Data, 0o644); err != nil {
			out[i].Err = err
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out[i].OutputName = name
		out[i].OutputPath = dstPath
	}
	return out, firstErr
}

// BuildZipBytes packages all successful results into an in-memory ZIP archive.
func BuildZipBytes(results []Result) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := make(map[string]int, len(results))
	written := 0
	for _, r := range results {
		if r.Err != nil || len(r.Data) == 0 {
			continue
		}
		name := uniqueName(r.OutputName, used)
		hdr := &zip.FileHeader{
			Name:   name,
			Method: zip.Store, // JPEG and PNG are already compressed
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := w.Write(r.Data); err != nil {
			_ = zw.Close()
			return nil, err
		}
		written++
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if written == 0 {
		return nil, errors.New("no converted images to bundle")
	}
	return buf.Bytes(), nil
}

// WriteZip packages all successful results into a single .zip file at zipPath.
func WriteZip(results []Result, zipPath string) error {
	data, err := BuildZipBytes(results)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(zipPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(zipPath, data, 0o644)
}

func uniqueName(name string, used map[string]int) string {
	key := strings.ToLower(name)
	count := used[key]
	if count == 0 {
		used[key] = 1
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for {
		candidate := fmt.Sprintf("%s (%d)%s", stem, count, ext)
		ck := strings.ToLower(candidate)
		if used[ck] == 0 {
			used[key] = count + 1
			used[ck] = 1
			return candidate
		}
		count++
	}
}

func samePath(a, b string) bool {
	ap, err1 := filepath.Abs(a)
	bp, err2 := filepath.Abs(b)
	if err1 != nil || err2 != nil {
		return a == b
	}
	return ap == bp
}

// FormatBytes renders a byte count in human-readable units.
func FormatBytes(n int64) string {
	if n < 0 {
		return "0 B"
	}
	const (
		kb = 1024
		mb = kb * 1024
		gb = mb * 1024
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
