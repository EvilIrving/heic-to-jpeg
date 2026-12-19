package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/EvilIrving/heic-to-jpeg/internal/converter"
)

// AppVersion is the semantic version of HEIC to JPEG.
const AppVersion = "2.0.0"

// shouldRunCLI reports whether command-line arguments request headless CLI conversion
// instead of launching the native desktop GUI.
func shouldRunCLI(args []string) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "--nsgo-") || strings.HasPrefix(a, "-nsgo-") {
			continue
		}
		name := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		switch name {
		case "in", "out", "format", "quality", "max-dim", "workers", "version", "h", "help":
			if strings.HasPrefix(a, "-") {
				return true
			}
		}
	}
	return false
}

func runCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("heic-to-jpeg", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		inPath     string
		outPath    string
		formatStr  string
		quality    int
		maxDim     int
		workers    int
		showVer    bool
	)
	fs.StringVar(&inPath, "in", "", "Input image file or directory (.heic, .heif, .jpg, .png, .gif)")
	fs.StringVar(&outPath, "out", "", "Output directory or .zip file path")
	fs.StringVar(&formatStr, "format", "jpeg", "Output format: jpeg or png")
	fs.IntVar(&quality, "quality", converter.DefaultQuality, "JPEG quality (10-100)")
	fs.IntVar(&maxDim, "max-dim", 0, "Optional maximum width/height in pixels (0 keeps original)")
	fs.IntVar(&workers, "workers", 0, "Concurrent worker count (0 uses CPU count)")
	fs.BoolVar(&showVer, "version", false, "Print version and exit")

	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "HEIC to JPEG v%s — offline cross-platform HEIC/HEIF batch converter\n\n", AppVersion)
		_, _ = fmt.Fprintf(stderr, "Usage:\n  heic-to-jpeg                          Launch native desktop GUI\n")
		_, _ = fmt.Fprintf(stderr, "  heic-to-jpeg -in <file|dir> [flags]   Run headless batch conversion\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if showVer {
		_, _ = fmt.Fprintf(stdout, "heic-to-jpeg %s\n", AppVersion)
		return 0
	}

	if strings.TrimSpace(inPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: -in is required")
		fs.Usage()
		return 2
	}

	format, err := converter.ParseFormat(formatStr)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	inputs, err := converter.CollectInputs(inPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: collect inputs: %v\n", err)
		return 1
	}
	if len(inputs) == 0 {
		_, _ = fmt.Fprintf(stderr, "error: no supported image files found in %s\n", inPath)
		return 1
	}

	if strings.TrimSpace(outPath) == "" {
		outPath = filepath.Dir(inputs[0])
	}

	opts := converter.Options{
		Format:       format,
		Quality:      quality,
		MaxDimension: maxDim,
		Workers:      workers,
	}

	results := converter.ConvertBatch(context.Background(), inputs, opts, func(done, total int, r converter.Result) {
		if r.Err != nil {
			_, _ = fmt.Fprintf(stderr, "[%d/%d] FAIL %s: %v\n", done, total, r.InputName, r.Err)
			return
		}
		_, _ = fmt.Fprintf(stdout, "[%d/%d] %s -> %s (%s -> %s, %+.0f%%)\n",
			done, total, r.InputName, r.OutputName,
			converter.FormatBytes(r.OriginalSize),
			converter.FormatBytes(r.ConvertedSize),
			-r.SavingsRatio(),
		)
	})

	var okCount, failCount int
	var origTotal, convTotal int64
	for _, r := range results {
		if r.Err != nil {
			failCount++
			continue
		}
		okCount++
		origTotal += r.OriginalSize
		convTotal += r.ConvertedSize
	}

	if okCount == 0 {
		_, _ = fmt.Fprintln(stderr, "error: all conversions failed")
		return 1
	}

	if strings.EqualFold(filepath.Ext(outPath), ".zip") {
		if err := converter.WriteZip(results, outPath); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: write zip: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Wrote ZIP archive: %s (%d files, %s -> %s)\n",
			outPath, okCount, converter.FormatBytes(origTotal), converter.FormatBytes(convTotal))
	} else {
		written, err := converter.WriteToDir(results, outPath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: write outputs: %v\n", err)
			return 1
		}
		for _, r := range written {
			if r.Err != nil {
				_, _ = fmt.Fprintf(stderr, "error: write %s: %v\n", r.OutputName, r.Err)
				failCount++
			}
		}
		_, _ = fmt.Fprintf(stdout, "Exported %d file(s) to %s (%s -> %s)\n",
			okCount, outPath, converter.FormatBytes(origTotal), converter.FormatBytes(convTotal))
	}

	if failCount > 0 {
		return 1
	}
	return 0
}
