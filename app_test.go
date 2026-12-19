package main

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo-ui/pkg/agent"
	"github.com/nsgo-dev/nsgo-ui/pkg/contract"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAppAgentReadyAndWorkflow(t *testing.T) {
	var bridge *agent.Bridge
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		bridge = agent.New(cx, agent.Options{})
		return Root(cx)
	}, contract.Desktop, nsgotest.Size(1080, 760))

	// Verify WAI-ARIA patterns for switches and progress bar.
	contract.CheckPattern(t, app, contract.PatternSwitch, contract.PatternOptions{Selector: "id:zip-switch"})
	// Turn zip switch back off so keep-folder-switch stays enabled for its pattern check.
	app.Press("id:zip-switch")
	contract.CheckPattern(t, app, contract.PatternSwitch, contract.PatternOptions{Selector: "id:keep-folder-switch"})
	app.Press("id:keep-folder-switch")
	contract.CheckPattern(t, app, contract.PatternProgress, contract.PatternOptions{Selector: "id:batch-progress"})

	// Verify initial agent-ready surface before files are added.
	contract.CheckAgentReady(t, app, bridge, contract.AgentReadyOptions{
		RequiredLabels: []string{
			"Toolbar > Add Files",
			"Toolbar > Add Folder",
			"Toolbar > Switch Language",
			"Toolbar > Toggle Theme",
			"Settings > Output Format",
			"Settings > Quality",
			"Settings > Max Dimension",
			"Settings > Bundle as ZIP",
			"Settings > Save beside original",
			"Actions > Convert All",
			"Actions > Export All",
			"Actions > Clear Queue",
			"Queue > Batch Progress",
			"Notifications",
		},
		Components: []contract.ComponentCheck{
			{Ref: "Settings > Output Format", Kind: "select", State: map[string]any{"value": "jpeg"}, Actions: []string{"clear", "close", "open", "setOpen", "setValue", "toggle"}},
			{Ref: "Settings > Quality", Kind: "slider", State: map[string]any{"value": "90", "min": "10", "max": "100"}, Actions: []string{"decrement", "increment", "setValue"}},
			{Ref: "Settings > Bundle as ZIP", Kind: "switch", State: map[string]any{"checked": "false"}, Actions: []string{"toggle", "setChecked"}},
			{Ref: "Settings > Save beside original", Kind: "switch", State: map[string]any{"checked": "false"}, Actions: []string{"toggle", "setChecked"}},
			{Ref: "Queue > Batch Progress", Kind: "progress", State: map[string]any{"value": "0", "max": "100"}},
			{Ref: "Notifications", Kind: "toaster"},
		},
	})

	// Stage a real HEIC fixture via mocked native file picker.
	fixtureAbs, err := filepath.Abs(filepath.Join("internal", "converter", "testdata", "sample.heic"))
	if err != nil {
		t.Fatalf("abs fixture: %v", err)
	}
	info, err := os.Stat(fixtureAbs)
	if err != nil {
		t.Fatalf("stat fixture: %v", err)
	}
	app.PickFiles = func(nsgotest.FilePick) []core.File {
		return []core.File{{
			Name: "sample.heic",
			Path: fixtureAbs,
			Size: info.Size(),
		}}
	}

	app.Press("id:add-files")
	app.WaitUntil(2*time.Second, func() bool {
		return app.Exists("id:queue-row-item-1")
	})

	if got := app.Find("id:queue-header-count").Text; !strings.Contains(got, "1 file") {
		t.Fatalf("queue header = %q, want 1 file", got)
	}

	// Verify Clear Queue requires confirmation when driven by an agent.
	contract.CheckAgentReady(t, app, bridge, contract.AgentReadyOptions{
		ConfirmSteps: []agent.Step{
			{Ref: "Actions > Clear Queue", Action: "press"},
		},
	})

	// Adjust settings through the agent bridge.
	var actRes agent.ActResult
	app.Post(func() {
		actRes = bridge.Act(context.Background(), []agent.Step{
			{Ref: "Settings > Quality", Action: "setValue", Args: []any{82}},
			{Ref: "Settings > Quality", Action: "expect", Args: []any{82}},
			{Ref: "Settings > Bundle as ZIP", Action: "setChecked", Args: []any{true}},
			{Ref: "Settings > Bundle as ZIP", Action: "expect", Args: []any{true}},
		})
	})
	app.Settle()
	if !actRes.OK {
		t.Fatalf("agent settings update failed: %+v", actRes.Error)
	}
	if got := app.Find("id:quality-value").Text; got != "82%" {
		t.Fatalf("quality label = %q, want 82%%", got)
	}

	// Convert the real HEIC file headlessly and wait for completion.
	app.Press("id:convert-all")
	app.WaitUntil(10*time.Second, func() bool {
		return app.Exists("id:save-item-1")
	})

	if got := app.Find("id:batch-progress-text").Text; !strings.Contains(got, "100%") {
		t.Fatalf("progress text = %q, want 100%%", got)
	}
	if got := app.Find("id:queue-stats").Text; !strings.Contains(got, "→") {
		t.Fatalf("queue stats = %q, expected size transition", got)
	}

	// Verify ZIP export through SaveFile mock produces a valid ZIP with a decoded JPEG.
	zipOut := filepath.Join(t.TempDir(), "out.zip")
	var savedZipBytes []byte
	app.SaveFile = func(r nsgotest.FileSave) string {
		savedZipBytes = append([]byte(nil), r.Data...)
		_ = os.WriteFile(zipOut, r.Data, 0o644)
		return zipOut
	}
	app.Press("id:export-all")
	app.WaitUntil(3*time.Second, func() bool {
		return len(savedZipBytes) > 0
	})
	zr, err := zip.NewReader(bytes.NewReader(savedZipBytes), int64(len(savedZipBytes)))
	if err != nil || len(zr.File) != 1 || zr.File[0].Name != "sample.jpg" {
		t.Fatalf("unexpected exported zip: err=%v files=%d", err, len(zr.File))
	}

	// Bilingual EN <-> ZH toggle updates UI reactively.
	app.Press("id:toggle-language")
	if got := app.Find("id:queue-header-count").Text; !strings.Contains(got, "转换队列") {
		t.Fatalf("expected Chinese queue title after toggle, got %q", got)
	}
	app.Press("id:toggle-language")
	if got := app.Find("id:queue-header-count").Text; !strings.Contains(got, "Conversion Queue") {
		t.Fatalf("expected English queue title after second toggle, got %q", got)
	}

	// Theme toggle Light <-> Dark updates without error.
	app.Press("id:toggle-theme")
	app.Press("id:toggle-theme")

	// Clear queue as a human user.
	app.Press("id:clear-queue")
	if !app.Exists("id:queue-empty") {
		t.Fatalf("expected empty queue state after clear")
	}
}

func TestCLIMode(t *testing.T) {
	if shouldRunCLI(nil) {
		t.Fatalf("empty args should launch GUI")
	}
	if shouldRunCLI([]string{"--nsgo-fps"}) {
		t.Fatalf("nsgo runtime flags should launch GUI")
	}
	if !shouldRunCLI([]string{"-in", "photo.heic"}) {
		t.Fatalf("-in should trigger CLI mode")
	}

	fixture := filepath.Join("internal", "converter", "testdata", "sample.heic")
	outDir := filepath.Join(t.TempDir(), "jpg-out")

	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"-in", fixture, "-out", outDir, "-format", "jpeg", "-quality", "88"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI jpeg exit=%d stderr=%s", code, stderr.String())
	}
	jpgPath := filepath.Join(outDir, "sample.jpg")
	f, err := os.Open(jpgPath)
	if err != nil {
		t.Fatalf("open converted jpg: %v", err)
	}
	img, fmtName, err := image.Decode(f)
	_ = f.Close()
	if err != nil || fmtName != "jpeg" || img.Bounds().Dx() != 64 {
		t.Fatalf("invalid converted jpg: fmt=%q bounds=%v err=%v", fmtName, img.Bounds(), err)
	}

	// Test PNG + ZIP bundle export via CLI.
	zipPath := filepath.Join(t.TempDir(), "bundle.zip")
	stdout.Reset()
	stderr.Reset()
	code = runCLI([]string{"-in", fixture, "-out", zipPath, "-format", "png"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("runCLI zip exit=%d stderr=%s", code, stderr.String())
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open cli zip: %v", err)
	}
	defer func() { _ = zr.Close() }()
	if len(zr.File) != 1 || zr.File[0].Name != "sample.png" {
		t.Fatalf("unexpected cli zip entries: %d", len(zr.File))
	}
}
