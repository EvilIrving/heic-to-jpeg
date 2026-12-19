package main

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/EvilIrving/heic-to-jpeg/internal/converter"
	"github.com/EvilIrving/heic-to-jpeg/locales"
	"github.com/nsgo-dev/nsgo-ui/pkg/agent"
	"github.com/nsgo-dev/nsgo-ui/pkg/nsgoui"
	"github.com/nsgo-dev/nsgo-ui/pkg/progress"
	"github.com/nsgo-dev/nsgo-ui/pkg/toast"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type itemStatus uint8

const (
	statusWaiting itemStatus = iota
	statusConverting
	statusDone
	statusFailed
)

type queueItem struct {
	ID            string
	Path          string
	Name          string
	RawData       []byte // populated when picked without a disk path
	OriginalSize  int64
	InputFormat   string
	OutputName    string
	OutputPath    string
	OutputFormat  converter.Format
	ConvertedSize int64
	Width         int
	Height        int
	Data          []byte
	Thumbnail     *image.RGBA
	ThumbVersion  uint64
	Savings       float64
	Status        itemStatus
	ErrMsg        string
}

type appState struct {
	cx       *core.Scope
	appCtx   context.Context
	nextID   atomic.Uint64
	items    *core.Signal[[]queueItem]
	format   *core.Signal[converter.Format]
	quality  *core.Signal[int]
	maxDim   *core.Signal[int]
	zipMode  *core.Signal[bool]
	keepDir  *core.Signal[bool]
	busy     *core.Signal[bool]
	doneCnt  *core.Signal[int]
	totalCnt *core.Signal[int]
	locale   *core.Signal[string]
	dark     *core.Signal[bool]
	dragging *core.Signal[bool]
	toasts   *toast.Manager
}

func newAppState(cx *core.Scope) *appState {
	return &appState{
		cx:       cx,
		appCtx:   cx.Context(),
		items:    core.NewSignalFunc(cx, []queueItem(nil), func(a, b []queueItem) bool { return false }),
		format:   core.NewSignal(cx, converter.FormatJPEG),
		quality:  core.NewSignal(cx, converter.DefaultQuality),
		maxDim:   core.NewSignal(cx, 0),
		zipMode:  core.NewSignal(cx, false),
		keepDir:  core.NewSignal(cx, false),
		busy:     core.NewSignal(cx, false),
		doneCnt:  core.NewSignal(cx, 0),
		totalCnt: core.NewSignal(cx, 0),
		locale:   core.NewSignal(cx, "en"),
		dark:     core.NewSignal(cx, cx.Dark()),
		dragging: core.NewSignal(cx, false),
		toasts:   toast.NewManager(cx),
	}
}

func (s *appState) newID() string {
	return fmt.Sprintf("item-%d", s.nextID.Add(1))
}

func (s *appState) convertedItems() []queueItem {
	all := s.items.Get()
	var out []queueItem
	for _, it := range all {
		if it.Status == statusDone && len(it.Data) > 0 {
			out = append(out, it)
		}
	}
	return out
}

func (s *appState) progressPercent() float64 {
	total := s.totalCnt.Get()
	if total <= 0 {
		return 0
	}
	done := s.doneCnt.Get()
	return float64(done) * 100 / float64(total)
}

func (s *appState) totalStats() (origBytes, convBytes int64, done int) {
	for _, it := range s.items.Get() {
		origBytes += it.OriginalSize
		if it.Status == statusDone {
			convBytes += it.ConvertedSize
			done++
		}
	}
	return origBytes, convBytes, done
}

func (s *appState) addPickedFiles(files []core.File) {
	if len(files) == 0 {
		return
	}
	ctx := s.appCtx
	go func() {
		var incoming []queueItem
		for _, f := range files {
			if ctx.Err() != nil {
				return
			}
			name := f.Name
			if name == "" && f.Path != "" {
				name = filepath.Base(f.Path)
			}
			if !converter.IsSupportedFile(name) {
				continue
			}
			it := queueItem{
				ID:           s.newID(),
				Path:         f.Path,
				Name:         name,
				OriginalSize: f.Size,
				InputFormat:  strings.TrimPrefix(strings.ToUpper(filepath.Ext(name)), "."),
				Status:       statusWaiting,
			}
			if f.Path != "" {
				if st, err := os.Stat(f.Path); err == nil {
					it.OriginalSize = st.Size()
				}
			} else {
				rc, err := f.Open()
				if err != nil {
					continue
				}
				raw, err := io.ReadAll(rc)
				_ = rc.Close()
				if err != nil {
					continue
				}
				it.RawData = raw
				it.OriginalSize = int64(len(raw))
			}
			incoming = append(incoming, it)
		}

		s.cx.Post(func() {
			if len(incoming) == 0 {
				s.toasts.Add(toast.Message{
					Title: locales.ToastNoSupported(s.cx),
					Type:  toast.TypeWarning,
				})
				return
			}
			s.appendItems(incoming)
		})
	}()
}

func (s *appState) addPaths(paths []string) {
	if len(paths) == 0 {
		return
	}
	ctx := s.appCtx
	go func() {
		var incoming []queueItem
		seen := make(map[string]bool)
		for _, p := range paths {
			if ctx.Err() != nil {
				return
			}
			collected, err := converter.CollectInputs(p)
			if err != nil {
				continue
			}
			for _, fp := range collected {
				if seen[fp] || !converter.IsSupportedFile(fp) {
					continue
				}
				seen[fp] = true
				var sz int64
				if st, err := os.Stat(fp); err == nil {
					sz = st.Size()
				}
				incoming = append(incoming, queueItem{
					ID:           s.newID(),
					Path:         fp,
					Name:         filepath.Base(fp),
					OriginalSize: sz,
					InputFormat:  strings.TrimPrefix(strings.ToUpper(filepath.Ext(fp)), "."),
					Status:       statusWaiting,
				})
			}
		}
		s.cx.Post(func() {
			if len(incoming) == 0 {
				s.toasts.Add(toast.Message{
					Title: locales.ToastNoSupported(s.cx),
					Type:  toast.TypeWarning,
				})
				return
			}
			s.appendItems(incoming)
		})
	}()
}

func (s *appState) appendItems(incoming []queueItem) {
	existing := s.items.GetUntracked()
	known := make(map[string]bool, len(existing))
	for _, it := range existing {
		if it.Path != "" {
			known[it.Path] = true
		}
	}
	var added []queueItem
	for _, it := range incoming {
		if it.Path != "" && known[it.Path] {
			continue
		}
		if it.Path != "" {
			known[it.Path] = true
		}
		added = append(added, it)
	}
	if len(added) == 0 {
		return
	}
	next := make([]queueItem, 0, len(existing)+len(added))
	next = append(next, existing...)
	next = append(next, added...)
	s.items.Set(next)
	s.totalCnt.Set(len(next))
	s.toasts.Add(toast.Message{
		Title: locales.ToastAdded(s.cx, len(added)),
		Type:  toast.TypeInfo,
	})
}

func (s *appState) pickFiles() {
	start, _ := desktop.UserDir(s.cx, desktop.PicturesDir)
	s.cx.PickFiles(core.PickFilesOptions{
		Multiple:  true,
		Types:     converter.SupportedExtensions,
		TypesName: "Images (HEIC, HEIF, PNG, JPEG, GIF)",
		Title:     locales.AddFiles(s.cx),
		Start:     start,
	}, func(files []core.File, err error) {
		if err != nil || len(files) == 0 {
			return
		}
		s.addPickedFiles(files)
	})
}

func (s *appState) pickFolder() {
	start, _ := desktop.UserDir(s.cx, desktop.PicturesDir)
	s.cx.PickDirectories(core.PickDirectoriesOptions{
		Multiple: false,
		Title:    locales.AddFolder(s.cx),
		Start:    start,
	}, func(dirs []core.Directory, err error) {
		if err != nil || len(dirs) == 0 {
			return
		}
		var paths []string
		for _, d := range dirs {
			if d.Path != "" {
				paths = append(paths, d.Path)
			}
		}
		if len(paths) > 0 {
			s.addPaths(paths)
		}
	})
}

func (s *appState) handleDroppedURIs(uris []string) {
	if len(uris) == 0 {
		return
	}
	var paths []string
	var files []core.File
	for _, raw := range uris {
		f, err := core.FileFromURL(raw)
		if err != nil {
			continue
		}
		if f.Path != "" {
			paths = append(paths, f.Path)
		} else {
			files = append(files, f)
		}
	}
	if len(paths) > 0 {
		s.addPaths(paths)
	}
	if len(files) > 0 {
		s.addPickedFiles(files)
	}
}

func (s *appState) removeItem(id string) {
	if s.busy.GetUntracked() {
		return
	}
	cur := s.items.GetUntracked()
	next := make([]queueItem, 0, len(cur))
	done := 0
	for _, it := range cur {
		if it.ID == id {
			continue
		}
		if it.Status == statusDone {
			done++
		}
		next = append(next, it)
	}
	s.items.Set(next)
	s.doneCnt.Set(done)
	s.totalCnt.Set(len(next))
}

func (s *appState) clearQueue() {
	if s.busy.GetUntracked() {
		return
	}
	s.items.Set(nil)
	s.doneCnt.Set(0)
	s.totalCnt.Set(0)
	s.toasts.Add(toast.Message{
		Title: locales.ToastCleared(s.cx),
		Type:  toast.TypeInfo,
	})
}

func (s *appState) convertAll() {
	if s.busy.GetUntracked() {
		return
	}
	cur := s.items.GetUntracked()
	if len(cur) == 0 {
		return
	}

	opts := converter.Options{
		Format:            s.format.GetUntracked(),
		Quality:           s.quality.GetUntracked(),
		MaxDimension:      s.maxDim.GetUntracked(),
		GenerateThumbnail: true,
		ThumbnailSize:     96,
	}

	snapshot := make([]queueItem, len(cur))
	copy(snapshot, cur)
	for i := range snapshot {
		snapshot[i].Status = statusConverting
		snapshot[i].ErrMsg = ""
		snapshot[i].OutputPath = ""
	}

	s.cx.Batch(func() {
		s.busy.Set(true)
		s.doneCnt.Set(0)
		s.totalCnt.Set(len(snapshot))
		s.items.Set(snapshot)
	})

	ctx := s.appCtx
	go func() {
		total := len(snapshot)
		var okCount, failCount int

		// Separate disk-backed paths for concurrent worker pool and in-memory blobs.
		diskIndices := make([]int, 0, total)
		diskPaths := make([]string, 0, total)
		memIndices := make([]int, 0)
		for i, it := range snapshot {
			if it.Path != "" {
				diskIndices = append(diskIndices, i)
				diskPaths = append(diskPaths, it.Path)
			} else {
				memIndices = append(memIndices, i)
			}
		}

		var completed atomic.Int64
		applyResult := func(id string, res converter.Result) {
			done := int(completed.Add(1))
			if res.Err != nil {
				failCount++
			} else {
				okCount++
			}
			s.cx.Post(func() {
				list := s.items.GetUntracked()
				updated := make([]queueItem, len(list))
				copy(updated, list)
				for idx := range updated {
					if updated[idx].ID != id {
						continue
					}
					if res.Err != nil {
						updated[idx].Status = statusFailed
						updated[idx].ErrMsg = res.Err.Error()
					} else {
						updated[idx].Status = statusDone
						updated[idx].InputFormat = strings.ToUpper(res.InputFormat)
						updated[idx].OutputName = res.OutputName
						updated[idx].OutputFormat = res.OutputFormat
						updated[idx].OriginalSize = res.OriginalSize
						updated[idx].ConvertedSize = res.ConvertedSize
						updated[idx].Width = res.Width
						updated[idx].Height = res.Height
						updated[idx].Data = res.Data
						updated[idx].Thumbnail = res.Thumbnail
						updated[idx].ThumbVersion++
						updated[idx].Savings = res.SavingsRatio()
						updated[idx].ErrMsg = ""
					}
					break
				}
				s.cx.Batch(func() {
					s.items.Set(updated)
					s.doneCnt.Set(done)
				})
			})
		}

		if len(diskPaths) > 0 {
			pathToID := make(map[string]string, len(diskIndices))
			for _, idx := range diskIndices {
				pathToID[snapshot[idx].Path] = snapshot[idx].ID
			}
			converter.ConvertBatch(ctx, diskPaths, opts, func(_, _ int, res converter.Result) {
				if id, ok := pathToID[res.InputPath]; ok {
					applyResult(id, res)
				}
			})
		}

		for _, idx := range memIndices {
			if ctx.Err() != nil {
				break
			}
			it := snapshot[idx]
			res := converter.ConvertBytes(it.RawData, it.Name, opts)
			applyResult(it.ID, res)
		}

		s.cx.Post(func() {
			s.busy.Set(false)
			if failCount > 0 {
				s.toasts.Add(toast.Message{
					Title: locales.ToastConvertedErrors(s.cx, strconv.Itoa(okCount), strconv.Itoa(total), strconv.Itoa(failCount)),
					Type:  toast.TypeWarning,
				})
			} else {
				s.toasts.Add(toast.Message{
					Title: locales.ToastConverted(s.cx, strconv.Itoa(okCount), strconv.Itoa(total)),
					Type:  toast.TypeSuccess,
				})
			}
		})
	}()
}

func (s *appState) exportAll() {
	if s.busy.GetUntracked() {
		return
	}
	list := s.items.GetUntracked()
	var results []converter.Result
	for _, it := range list {
		if it.Status == statusDone && len(it.Data) > 0 {
			results = append(results, converter.Result{
				InputPath:    it.Path,
				InputName:    it.Name,
				OutputName:   it.OutputName,
				OutputFormat: it.OutputFormat,
				Data:         it.Data,
			})
		}
	}
	if len(results) == 0 {
		return
	}

	if s.zipMode.GetUntracked() {
		start, _ := desktop.UserDir(s.cx, desktop.DownloadsDir)
		go func() {
			zipData, err := converter.BuildZipBytes(results)
			s.cx.Post(func() {
				if err != nil {
					s.toasts.Add(toast.Message{
						Title:       locales.ToastExportFailed(s.cx),
						Description: err.Error(),
						Type:        toast.TypeError,
					})
					return
				}
				s.cx.SaveFile(core.SaveOptions{
					Name:  "converted-images.zip",
					MIME:  "application/zip",
					Start: start,
					Data:  zipData,
				}, func(saved bool, path string, err error) {
					if err != nil {
						s.toasts.Add(toast.Message{
							Title:       locales.ToastExportFailed(s.cx),
							Description: err.Error(),
							Type:        toast.TypeError,
						})
						return
					}
					if saved {
						s.toasts.Add(toast.Message{
							Title:       locales.ToastSavedZip(s.cx),
							Description: filepath.Base(path),
							Type:        toast.TypeSuccess,
						})
					}
				})
			})
		}()
		return
	}

	if s.keepDir.GetUntracked() {
		go func() {
			written, err := converter.WriteBesideOriginals(results)
			s.cx.Post(func() {
				if err != nil {
					s.toasts.Add(toast.Message{
						Title:       locales.ToastExportFailed(s.cx),
						Description: err.Error(),
						Type:        toast.TypeError,
					})
					return
				}
				s.recordOutputPaths(written)
				s.toasts.Add(toast.Message{
					Title: locales.ToastExportedBeside(s.cx),
					Type:  toast.TypeSuccess,
				})
			})
		}()
		return
	}

	start, _ := desktop.UserDir(s.cx, desktop.DownloadsDir)
	s.cx.PickDirectories(core.PickDirectoriesOptions{
		Multiple: false,
		Write:    true,
		Title:    locales.ExportAll(s.cx),
		Start:    start,
	}, func(dirs []core.Directory, err error) {
		if err != nil || len(dirs) == 0 || dirs[0].Path == "" {
			return
		}
		outDir := dirs[0].Path
		go func() {
			written, writeErr := converter.WriteToDir(results, outDir)
			s.cx.Post(func() {
				if writeErr != nil {
					s.toasts.Add(toast.Message{
						Title:       locales.ToastExportFailed(s.cx),
						Description: writeErr.Error(),
						Type:        toast.TypeError,
					})
					return
				}
				s.recordOutputPaths(written)
				s.toasts.Add(toast.Message{
					Title:       locales.ToastExportedDir(s.cx),
					Description: filepath.Base(outDir),
					Type:        toast.TypeSuccess,
				})
			})
		}()
	})
}

func (s *appState) recordOutputPaths(written []converter.Result) {
	byInput := make(map[string]string, len(written))
	for _, r := range written {
		if r.Err == nil && r.OutputPath != "" {
			byInput[r.InputPath] = r.OutputPath
		}
	}
	if len(byInput) == 0 {
		return
	}
	cur := s.items.GetUntracked()
	next := make([]queueItem, len(cur))
	copy(next, cur)
	for i := range next {
		if out, ok := byInput[next[i].Path]; ok {
			next[i].OutputPath = out
		}
	}
	s.items.Set(next)
}

func (s *appState) saveSingleItem(it queueItem) {
	if len(it.Data) == 0 {
		return
	}
	start, _ := desktop.UserDir(s.cx, desktop.DownloadsDir)
	if it.Path != "" {
		start = filepath.Dir(it.Path)
	}
	s.cx.SaveFile(core.SaveOptions{
		Name:  it.OutputName,
		MIME:  it.OutputFormat.MIME(),
		Start: start,
		Data:  it.Data,
	}, func(saved bool, path string, err error) {
		if err != nil {
			s.toasts.Add(toast.Message{
				Title:       locales.ToastExportFailed(s.cx),
				Description: err.Error(),
				Type:        toast.TypeError,
			})
			return
		}
		if saved {
			if path != "" {
				cur := s.items.GetUntracked()
				next := make([]queueItem, len(cur))
				copy(next, cur)
				for i := range next {
					if next[i].ID == it.ID {
						next[i].OutputPath = path
						break
					}
				}
				s.items.Set(next)
			}
			s.toasts.Add(toast.Message{
				Title:       locales.ToastSavedFile(s.cx),
				Description: it.OutputName,
				Type:        toast.TypeSuccess,
			})
		}
	})
}

func (s *appState) toggleLanguage() {
	if s.locale.GetUntracked() == "zh-Hans" {
		s.locale.Set("en")
		s.cx.SetLocale("en")
	} else {
		s.locale.Set("zh-Hans")
		s.cx.SetLocale("zh-Hans")
	}
}

func (s *appState) toggleTheme() {
	nextDark := !s.dark.GetUntracked()
	s.dark.Set(nextDark)
	if nextDark {
		s.cx.SetAppearance(core.AppearanceDark)
	} else {
		s.cx.SetAppearance(core.AppearanceLight)
	}
}

// Root builds the HEIC to JPEG native desktop interface.
func Root(cx *core.Scope) core.Node {
	bridge := agent.New(cx, agent.Options{})
	_ = bridge.RegisterMCP(cx)

	st := newAppState(cx)
	colors := ui.ColorsOf(cx)
	tints := ui.TintsOf(cx)

	cx.Effect(func() {
		desktop.SetTitle(cx, locales.AppName(cx))
	})
	desktop.OnOpenFiles(cx, func(paths []string) {
		st.addPaths(paths)
	})

	return core.View{
		TestID: "app-root",
		Style: core.Style{
			FlexGrow: 1,
		},
		StyleFunc: func() core.Style {
			return core.Style{Background: colors.Background()}
		},
		Children: []core.Node{
			renderHeader(cx, st, colors, tints),
			core.View{
				Style: core.Style{
					Direction: core.Row,
					FlexGrow:  1,
					Padding:   core.Edges{Top: 16, Right: 20, Bottom: 20, Left: 20},
					Gap:       16,
				},
				Children: []core.Node{
					renderSidebar(cx, st, colors),
					renderWorkspace(cx, st, colors, tints),
				},
			},
			renderToaster(cx, st, colors, tints),
		},
	}
}

func renderHeader(cx *core.Scope, st *appState, colors ui.Colors, tints ui.Tints) core.Node {
	return agent.Section{
		Label: "Toolbar",
		Style: core.Style{
			Direction:   core.Row,
			AlignItems:  core.AlignCenter,
			Padding:     core.Edges{Top: 14, Right: 20, Bottom: 14, Left: 20},
			Gap:         12,
			BorderWidth: 1,
			FlexShrink:  core.NoShrink,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Background:  colors.Surface(),
				BorderColor: colors.Border(),
			}
		},
		Children: []core.Node{
				// Brand icon + title
				core.View{
					Style: core.Style{
						Width:          core.Pt(36),
						Height:         core.Pt(36),
						CornerRadius:   10,
						BorderCurve:    core.BorderCurveContinuous,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						FlexShrink:     core.NoShrink,
					},
					StyleFunc: func() core.Style {
						return core.Style{Background: tints.Accent()}
					},
					Children: []core.Node{
						ui.Icon(lucide.Image, 18, colors.Accent),
					},
				},
				core.View{
					Style: core.Style{FlexGrow: 1, Gap: 2},
					Children: []core.Node{
						core.Text{
							TestID: "app-title",
							ContentFunc: func() string {
								return locales.AppName(cx)
							},
							Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold},
							StyleFunc: ui.Colored(colors.Text),
						},
						core.Text{
							ContentFunc: func() string {
								return locales.AppSubtitle(cx)
							},
							Style:     core.Style{FontSize: 12},
							StyleFunc: ui.Colored(colors.Muted),
						},
					},
				},
				// Primary intake actions + bilingual & theme toggles
				nsgoui.Button{
					TestID:   "add-files",
					Variant:  ui.ButtonPrimary,
					Icon:     lucide.Upload,
					TextFunc: func() string { return locales.AddFiles(cx) },
					LabelFunc: func() string { return locales.AddFiles(cx) },
					Disabled: st.busy.Get,
					OnPress:  st.pickFiles,
				},
				nsgoui.Button{
					TestID:   "add-folder",
					Variant:  ui.ButtonSecondary,
					Icon:     lucide.FolderOpen,
					TextFunc: func() string { return locales.AddFolder(cx) },
					LabelFunc: func() string { return locales.AddFolder(cx) },
					Disabled: st.busy.Get,
					OnPress:  st.pickFolder,
				},
				nsgoui.Button{
					TestID:    "toggle-language",
					Variant:   ui.ButtonOutline,
					Icon:      lucide.Languages,
					TextFunc:  func() string { return locales.LanguageShort(cx) },
					LabelFunc: func() string { return locales.LanguageToggle(cx) },
					OnPress:   st.toggleLanguage,
				},
				nsgoui.Button{
					TestID:  "toggle-theme",
					Variant: ui.ButtonOutline,
					Icon: func() *core.SVG {
						if st.dark.Get() {
							return lucide.Sun()
						}
						return lucide.Moon()
					},
					TextFunc: func() string {
						if st.dark.Get() {
							return locales.ThemeLight(cx)
						}
						return locales.ThemeDark(cx)
					},
					LabelFunc: func() string { return locales.ThemeToggle(cx) },
					OnPress:   st.toggleTheme,
				},
			},
	}
}

func renderSidebar(cx *core.Scope, st *appState, colors ui.Colors) core.Node {
	return core.View{
		Style: core.Style{
			Width:      core.Pt(292),
			FlexShrink: core.NoShrink,
			Gap:        14,
		},
		Children: []core.Node{
			// Settings card
			agent.Section{
				Label: "Settings",
				Style: core.Style{
					CornerRadius: 12,
					BorderCurve:  core.BorderCurveContinuous,
					BorderWidth:  1,
					Padding:      core.All(16),
					Gap:          14,
				},
				StyleFunc: func() core.Style {
					return core.Style{
						Background:  colors.Surface(),
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
							Children: []core.Node{
								ui.Icon(lucide.SlidersHorizontal, 15, colors.Muted),
								core.Text{
									ContentFunc: func() string { return locales.SectionSettings(cx) },
									Style:       core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
									StyleFunc:   ui.Colored(colors.Text),
								},
							},
						},
						// Output format select
						core.View{
							Style: core.Style{Gap: 6},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string { return locales.OutputFormat(cx) },
									Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
									StyleFunc:   ui.Colored(colors.Muted),
								},
								nsgoui.Select[converter.Format]{
									TestID:    "format-select",
									LabelFunc: func() string { return locales.OutputFormat(cx) },
									Style:     core.Style{Width: core.Pct(100)},
									Disabled:  st.busy.Get,
									Value:     st.format.Get,
									OnChange:  st.format.Set,
									OptionsFunc: func() []ui.Option[converter.Format] {
										return []ui.Option[converter.Format]{
											{Value: converter.FormatJPEG, Label: locales.FormatJPEG(cx), TestID: "format-jpeg"},
											{Value: converter.FormatPNG, Label: locales.FormatPNG(cx), TestID: "format-png"},
										}
									},
								},
							},
						},
						// JPEG quality slider
						core.View{
							Style: core.Style{Gap: 6},
							Children: []core.Node{
								core.View{
									Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
									Children: []core.Node{
										core.Text{
											ContentFunc: func() string { return locales.QualityLabel(cx) },
											Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
											StyleFunc:   ui.Colored(colors.Muted),
										},
										core.Text{
											TestID: "quality-value",
											ContentFunc: func() string {
												if st.format.Get() == converter.FormatPNG {
													return locales.QualityLossless(cx)
												}
												return fmt.Sprintf("%d%%", st.quality.Get())
											},
											Style:     core.Style{FontSize: 12, FontWeight: core.FontWeightSemibold},
											StyleFunc: ui.Colored(colors.Accent),
										},
									},
								},
								nsgoui.Slider{
									TestID:    "quality-slider",
									LabelFunc: func() string { return locales.QualityLabel(cx) },
									Min:       converter.MinQuality,
									Max:       converter.MaxQuality,
									Step:      1,
									Value:     func() float64 { return float64(st.quality.Get()) },
									OnChange:  func(v float64) { st.quality.Set(int(v + 0.5)) },
									Disabled: func() bool {
										return st.busy.Get() || st.format.Get() == converter.FormatPNG
									},
									ValueText: func(v float64) string { return fmt.Sprintf("%.0f%%", v) },
								},
							},
						},
						// Max dimension select
						core.View{
							Style: core.Style{Gap: 6},
							Children: []core.Node{
								core.Text{
									ContentFunc: func() string { return locales.MaxDimensionLabel(cx) },
									Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
									StyleFunc:   ui.Colored(colors.Muted),
								},
								nsgoui.Select[int]{
									TestID:    "max-dim-select",
									LabelFunc: func() string { return locales.MaxDimensionLabel(cx) },
									Style:     core.Style{Width: core.Pct(100)},
									Disabled:  st.busy.Get,
									Value:     st.maxDim.Get,
									OnChange:  st.maxDim.Set,
									OptionsFunc: func() []ui.Option[int] {
										return []ui.Option[int]{
											{Value: 0, Label: locales.DimOriginal(cx), TestID: "dim-0"},
											{Value: 3840, Label: locales.Dim4K(cx), TestID: "dim-3840"},
											{Value: 2048, Label: locales.Dim2048(cx), TestID: "dim-2048"},
											{Value: 1920, Label: locales.Dim1920(cx), TestID: "dim-1920"},
											{Value: 1280, Label: locales.Dim1280(cx), TestID: "dim-1280"},
										}
									},
								},
							},
						},
						// Bundle as ZIP switch
						renderSwitchRow(
							cx, colors, "zip-switch",
							func() string { return locales.ZipBundleLabel(cx) },
							func() string { return locales.ZipBundleHint(cx) },
							st.zipMode.Get,
							func(v bool) {
								st.zipMode.Set(v)
								if v {
									st.keepDir.Set(false)
								}
							},
							st.busy.Get,
						),
						// Save beside original switch
						renderSwitchRow(
							cx, colors, "keep-folder-switch",
							func() string { return locales.KeepFolderLabel(cx) },
							func() string { return locales.KeepFolderHint(cx) },
							st.keepDir.Get,
							st.keepDir.Set,
							func() bool { return st.busy.Get() || st.zipMode.Get() },
						),
					},
			},
			// Batch action buttons
			agent.Section{
				Label: "Actions",
				Style: core.Style{
					CornerRadius: 12,
					BorderCurve:  core.BorderCurveContinuous,
					BorderWidth:  1,
					Padding:      core.All(16),
					Gap:          10,
				},
				StyleFunc: func() core.Style {
					return core.Style{
						Background:  colors.Surface(),
						BorderColor: colors.Border(),
					}
				},
				Children: []core.Node{
						nsgoui.Button{
							TestID:        "convert-all",
							Variant:       ui.ButtonPrimary,
							Icon:          lucide.Play,
							Style:         core.Style{Width: core.Pct(100)},
							TextFunc:      func() string { return locales.ConvertAll(cx) },
							LabelFunc:     func() string { return locales.ConvertAll(cx) },
							Busy:          st.busy.Get,
							BusyLabelFunc: func() string { return locales.Converting(cx) },
							Disabled:      func() bool { return st.busy.Get() || len(st.items.Get()) == 0 },
							OnPress:       st.convertAll,
						},
						nsgoui.Button{
							TestID:  "export-all",
							Variant: ui.ButtonTinted,
							Icon: func() *core.SVG {
								if st.zipMode.Get() {
									return lucide.Archive()
								}
								return lucide.Download()
							},
							Style: core.Style{Width: core.Pct(100)},
							TextFunc: func() string {
								if st.zipMode.Get() {
									return locales.ExportZip(cx)
								}
								return locales.ExportAll(cx)
							},
							LabelFunc: func() string {
								if st.zipMode.Get() {
									return locales.ExportZip(cx)
								}
								return locales.ExportAll(cx)
							},
							Disabled: func() bool { return st.busy.Get() || len(st.convertedItems()) == 0 },
							OnPress:  st.exportAll,
						},
						agent.Confirm{
							Message: "Clears all files from the conversion queue.",
							Children: []core.Node{
								nsgoui.Button{
									TestID:    "clear-queue",
									Variant:   ui.ButtonDanger,
									Icon:      lucide.Trash,
									Style:     core.Style{Width: core.Pct(100)},
									TextFunc:  func() string { return locales.ClearQueue(cx) },
									LabelFunc: func() string { return locales.ClearQueue(cx) },
									Disabled:  func() bool { return st.busy.Get() || len(st.items.Get()) == 0 },
									OnPress:   st.clearQueue,
								},
							},
						},
					},
			},
		},
	}
}

func renderSwitchRow(
	cx *core.Scope,
	colors ui.Colors,
	testID string,
	title, hint func() string,
	checked func() bool,
	onChange func(bool),
	disabled func() bool,
) core.Node {
	return core.View{
		Style: core.Style{
			Direction:  core.Row,
			AlignItems: core.AlignCenter,
			Gap:        10,
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 2},
				Children: []core.Node{
					core.Text{
						ContentFunc: title,
						Style:       core.Style{FontSize: 13, FontWeight: core.FontWeightMedium},
						StyleFunc:   ui.Colored(colors.Text),
					},
					core.Text{
						ContentFunc: hint,
						Style:       core.Style{FontSize: 11},
						StyleFunc:   ui.Colored(colors.Muted),
					},
				},
			},
			nsgoui.Switch{
				TestID:    testID,
				LabelFunc: title,
				Checked:   checked,
				OnChange:  onChange,
				Disabled:  disabled,
			},
		},
	}
}

func renderWorkspace(cx *core.Scope, st *appState, colors ui.Colors, tints ui.Tints) core.Node {
	return agent.Section{
		Label: "Queue",
		Style: core.Style{
			FlexGrow: 1,
			Gap:      14,
		},
		Children: []core.Node{
				// Dropzone intake area
				core.View{
					TestID: "dropzone",
					OnPress: func(core.PressEvent) {
						if !st.busy.GetUntracked() {
							st.pickFiles()
						}
					},
					OnFileDragEnter: func() { st.dragging.Set(true) },
					OnFileDragLeave: func() { st.dragging.Set(false) },
					OnFileDrop: func(uris []string) {
						st.dragging.Set(false)
						st.handleDroppedURIs(uris)
					},
					Style: core.Style{
						CornerRadius:   12,
						BorderCurve:    core.BorderCurveContinuous,
						BorderWidth:    1.5,
						Padding:        core.Edges{Top: 18, Right: 20, Bottom: 18, Left: 20},
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Gap:            6,
						FlexShrink:     core.NoShrink,
					},
					StyleFunc: func() core.Style {
						bg := colors.Surface()
						border := colors.Border()
						if st.dragging.Get() {
							bg = tints.Accent()
							border = colors.Accent()
						}
						return core.Style{
							Background:  bg,
							BorderColor: border,
						}
					},
					Children: []core.Node{
						ui.Icon(lucide.Upload, 22, colors.Accent),
						core.Text{
							ContentFunc: func() string { return locales.DropTitle(cx) },
							Style:       core.Style{FontSize: 14, FontWeight: core.FontWeightMedium, TextAlign: core.TextAlignCenter},
							StyleFunc:   ui.Colored(colors.Text),
						},
						core.Text{
							ContentFunc: func() string { return locales.DropHint(cx) },
							Style:       core.Style{FontSize: 12, TextAlign: core.TextAlignCenter},
							StyleFunc:   ui.Colored(colors.Muted),
						},
					},
				},
				// Batch progress bar (nsgo-ui/pkg/progress)
				progress.Root{
					Value: st.progressPercent,
					Max:   100,
					ValueText: func(value, _ float64) string {
						return fmt.Sprintf("%.0f%% (%d/%d)", value, st.doneCnt.Get(), st.totalCnt.Get())
					},
					View: core.View{
						TestID:    "batch-progress",
						LabelFunc: func() string { return locales.ProgressLabel(cx) },
						Style: core.Style{
							CornerRadius: 12,
							BorderCurve:  core.BorderCurveContinuous,
							BorderWidth:  1,
							Padding:      core.Edges{Top: 12, Right: 16, Bottom: 12, Left: 16},
							Gap:          8,
							FlexShrink:   core.NoShrink,
						},
						StyleFunc: func() core.Style {
							return core.Style{
								Background:  colors.Surface(),
								BorderColor: colors.Border(),
							}
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, JustifyContent: core.JustifySpaceBetween, AlignItems: core.AlignCenter},
								Children: []core.Node{
									progress.Label{
										View: core.View{
											Children: []core.Node{
												core.Text{
													ContentFunc: func() string { return locales.ProgressLabel(cx) },
													Style:       core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
													StyleFunc:   ui.Colored(colors.Text),
												},
											},
										},
									},
									progress.Value{
										Text: core.Text{
											TestID:    "batch-progress-text",
											Style:     core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
											StyleFunc: ui.Colored(colors.Muted),
										},
									},
								},
							},
							progress.Track{
								View: core.View{
									Style: core.Style{
										Height:       core.Pt(6),
										CornerRadius: 3,
										Overflow:     core.Hidden,
									},
									StyleFunc: ui.Filled(colors.Inset),
									Children: []core.Node{
										progress.Indicator{
											View: core.View{
												Style: core.Style{
													Height:       core.Pt(6),
													CornerRadius: 3,
												},
												StyleFunc: ui.Filled(colors.Accent),
											},
										},
									},
								},
							},
						},
					},
				},
				// Queue container card
				core.View{
					Style: core.Style{
						FlexGrow:     1,
						CornerRadius: 12,
						BorderCurve:  core.BorderCurveContinuous,
						BorderWidth:  1,
						Overflow:     core.Hidden,
					},
					StyleFunc: func() core.Style {
						return core.Style{
							Background:  colors.Surface(),
							BorderColor: colors.Border(),
						}
					},
					Children: []core.Node{
						// Queue header bar
						core.View{
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifySpaceBetween,
								Padding:        core.Edges{Top: 12, Right: 16, Bottom: 12, Left: 16},
								BorderWidth:    1,
								FlexShrink:     core.NoShrink,
							},
							StyleFunc: func() core.Style {
								return core.Style{
									Background:  colors.Inset(),
									BorderColor: colors.Border(),
								}
							},
							Children: []core.Node{
								core.Text{
									TestID: "queue-header-count",
									ContentFunc: func() string {
										return fmt.Sprintf("%s · %s", locales.QueueTitle(cx), locales.QueueCount(cx, len(st.items.Get())))
									},
									Style:     core.Style{FontSize: 13, FontWeight: core.FontWeightSemibold},
									StyleFunc: ui.Colored(colors.Text),
								},
								core.Text{
									TestID: "queue-stats",
									ContentFunc: func() string {
										orig, conv, done := st.totalStats()
										if done == 0 || orig == 0 {
											return ""
										}
										ratio := (float64(orig-conv) / float64(orig)) * 100
										return fmt.Sprintf("%s → %s (%+.0f%%)", converter.FormatBytes(orig), converter.FormatBytes(conv), -ratio)
									},
									Style:     core.Style{FontSize: 12, FontWeight: core.FontWeightMedium},
									StyleFunc: ui.Colored(colors.Up),
								},
							},
						},
						// Queue list or empty placeholder
						core.Show{
							When: func() bool { return len(st.items.Get()) == 0 },
							Then: func(*core.Scope) core.Node {
								return core.View{
									TestID: "queue-empty",
									Style: core.Style{
										FlexGrow:       1,
										Padding:        core.All(32),
										AlignItems:     core.AlignCenter,
										JustifyContent: core.JustifyCenter,
										Gap:            8,
									},
									Children: []core.Node{
										ui.Icon(lucide.FileImage, 28, colors.Faint),
										core.Text{
											ContentFunc: func() string { return locales.QueueEmpty(cx) },
											Style:       core.Style{FontSize: 13, TextAlign: core.TextAlignCenter},
											StyleFunc:   ui.Colored(colors.Muted),
										},
									},
								}
							},
							Else: func(*core.Scope) core.Node {
								return core.Scroll{
									Style: core.Style{FlexGrow: 1},
									Children: []core.Node{
										core.View{
											Style: core.Style{Padding: core.All(12), Gap: 8},
											Children: []core.Node{
												core.Each(st.items.Get, func(it queueItem) string { return it.ID },
													func(cx *core.Scope, item func() queueItem, _ func() int) core.Node {
														return renderQueueRow(cx, st, item, colors, tints)
													}),
											},
										},
									},
								}
							},
						},
					},
				},
			},
	}
}

func renderQueueRow(
	cx *core.Scope,
	st *appState,
	item func() queueItem,
	colors ui.Colors,
	tints ui.Tints,
) core.Node {
	id := core.Untracked(cx, item).ID
	return core.View{
		TestID: "queue-row-" + id,
		Style: core.Style{
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			Gap:          12,
			Padding:      core.All(10),
			CornerRadius: 10,
			BorderCurve:  core.BorderCurveContinuous,
			BorderWidth:  1,
		},
		StyleFunc: func() core.Style {
			return core.Style{
				Background:  colors.Raised(),
				BorderColor: colors.Line(),
			}
		},
		Children: []core.Node{
			// Thumbnail or icon fallback
			core.Show{
				When: func() bool { return item().Thumbnail != nil },
				Then: func(*core.Scope) core.Node {
					return core.Image{
						ResizeMode: core.Cover,
						SourceFunc: func() core.ImageSource {
							it := item()
							return core.ImageSource{
								Pixels:  it.Thumbnail,
								Frozen:  true,
								Version: it.ThumbVersion,
							}
						},
						Style: core.Style{
							Width:        core.Pt(44),
							Height:       core.Pt(44),
							CornerRadius: 8,
							BorderCurve:  core.BorderCurveContinuous,
							FlexShrink:   core.NoShrink,
						},
					}
				},
				Else: func(*core.Scope) core.Node {
					return core.View{
						Style: core.Style{
							Width:          core.Pt(44),
							Height:         core.Pt(44),
							CornerRadius:   8,
							BorderCurve:    core.BorderCurveContinuous,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							FlexShrink:     core.NoShrink,
						},
						StyleFunc: ui.Filled(colors.Inset),
						Children: []core.Node{
							ui.Icon(lucide.FileImage, 20, colors.Muted),
						},
					}
				},
			},
			// File metadata & size transition
			core.View{
				Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 3},
				Children: []core.Node{
					core.Text{
						MaxLines: 1,
						ContentFunc: func() string {
							it := item()
							if it.Status == statusDone && it.OutputName != "" {
								return it.Name + " → " + it.OutputName
							}
							return it.Name
						},
						Style:     core.Style{FontSize: 13, FontWeight: core.FontWeightMedium},
						StyleFunc: ui.Colored(colors.Text),
					},
					core.Text{
						MaxLines: 1,
						ContentFunc: func() string {
							it := item()
							switch it.Status {
							case statusDone:
								dims := ""
								if it.Width > 0 && it.Height > 0 {
									dims = fmt.Sprintf(" · %d×%d", it.Width, it.Height)
								}
								return fmt.Sprintf("%s → %s (%+.0f%%)%s",
									converter.FormatBytes(it.OriginalSize),
									converter.FormatBytes(it.ConvertedSize),
									-it.Savings,
									dims,
								)
							case statusFailed:
								return it.ErrMsg
							default:
								if it.InputFormat != "" {
									return fmt.Sprintf("%s · %s", it.InputFormat, converter.FormatBytes(it.OriginalSize))
								}
								return converter.FormatBytes(it.OriginalSize)
							}
						},
						Style: core.Style{FontSize: 11},
						StyleFunc: func() core.Style {
							if item().Status == statusFailed {
								return core.Style{Color: colors.Danger()}
							}
							return core.Style{Color: colors.Muted()}
						},
					},
				},
			},
			// Status badge
			core.View{
				Style: core.Style{
					Padding:      core.Edges{Top: 4, Right: 8, Bottom: 4, Left: 8},
					CornerRadius: 999,
					FlexShrink:   core.NoShrink,
				},
				StyleFunc: func() core.Style {
					switch item().Status {
					case statusDone:
						return core.Style{Background: tints.Up()}
					case statusFailed:
						return core.Style{Background: tints.Danger()}
					case statusConverting:
						return core.Style{Background: tints.Accent()}
					default:
						return core.Style{Background: colors.Inset()}
					}
				},
				Children: []core.Node{
					core.Text{
						ContentFunc: func() string {
							switch item().Status {
							case statusDone:
								return locales.StatusDone(cx)
							case statusFailed:
								return locales.StatusFailed(cx)
							case statusConverting:
								return locales.StatusConverting(cx)
							default:
								return locales.StatusWaiting(cx)
							}
						},
						Style: core.Style{FontSize: 11, FontWeight: core.FontWeightMedium},
						StyleFunc: func() core.Style {
							switch item().Status {
							case statusDone:
								return core.Style{Color: colors.Up()}
							case statusFailed:
								return core.Style{Color: colors.Danger()}
							case statusConverting:
								return core.Style{Color: colors.Accent()}
							default:
								return core.Style{Color: colors.Muted()}
							}
						},
					},
				},
			},
			// Per-row Save button (when converted)
			core.Show{
				When: func() bool { return item().Status == statusDone && len(item().Data) > 0 },
				Then: func(*core.Scope) core.Node {
					return nsgoui.Button{
						TestID:    "save-" + id,
						Variant:   ui.ButtonSecondary,
						Size:      ui.SizeSmall,
						Icon:      lucide.Download,
						TextFunc:  func() string { return locales.RowSave(cx) },
						LabelFunc: func() string { return locales.RowSave(cx) + " " + item().Name },
						OnPress:   func() { st.saveSingleItem(item()) },
					}
				},
			},
			// Reveal in Finder/Explorer when exported to disk
			core.Show{
				When: func() bool { return item().OutputPath != "" },
				Then: func(*core.Scope) core.Node {
					return nsgoui.Button{
						TestID:    "reveal-" + id,
						Variant:   ui.ButtonGhost,
						Size:      ui.SizeSmall,
						Icon:      lucide.FolderOpen,
						LabelFunc: func() string { return locales.RowReveal(cx) + " " + item().Name },
						OnPress: func() {
							p := item().OutputPath
							if p != "" {
								desktop.RevealFile(cx, p, nil)
							}
						},
					}
				},
			},
			// Remove row button
			nsgoui.Button{
				TestID:    "remove-" + id,
				Variant:   ui.ButtonGhost,
				Size:      ui.SizeSmall,
				Icon:      lucide.X,
				LabelFunc: func() string { return locales.RowRemove(cx) + " " + item().Name },
				Disabled:  st.busy.Get,
				OnPress:   func() { st.removeItem(id) },
			},
		},
	}
}

func renderToaster(cx *core.Scope, st *appState, colors ui.Colors, tints ui.Tints) core.Node {
	return toast.Toaster{
		Manager: st.toasts,
		Label:   "Notifications",
		Gap:     8,
		View: core.View{
			TestID: "toaster",
			Style:  core.Style{Padding: core.All(16), Gap: 8},
		},
		Toast: func(cx *core.Scope, msg func() toast.Message) core.Node {
			return toast.Toast{
				View: core.View{
					Style: core.Style{
						Direction:    core.Row,
						AlignItems:   core.AlignCenter,
						Gap:          10,
						Padding:      core.Edges{Top: 10, Right: 12, Bottom: 10, Left: 12},
						CornerRadius: 10,
						BorderCurve:  core.BorderCurveContinuous,
						BorderWidth:  1,
						MinWidth:     core.Pt(240),
						MaxWidth:     core.Pt(360),
					},
					StyleFunc: func() core.Style {
						border := colors.Border()
						bg := colors.Surface()
						switch msg().Type {
						case toast.TypeSuccess:
							border = colors.Up()
						case toast.TypeError:
							border = colors.Danger()
						case toast.TypeWarning:
							border = colors.Warn()
						case toast.TypeInfo:
							border = tints.Accent()
						}
						return core.Style{
							Background:  bg,
							BorderColor: border,
						}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{FlexGrow: 1, Gap: 2},
							Children: []core.Node{
								toast.Title{
									View: core.View{
										Style:     core.Style{FontSize: 13, FontWeight: core.FontWeightMedium},
										StyleFunc: ui.Colored(colors.Text),
									},
								},
								toast.Description{
									View: core.View{
										Style:     core.Style{FontSize: 11},
										StyleFunc: ui.Colored(colors.Muted),
									},
								},
							},
						},
						toast.Close{
							View: core.View{
								Label:    "Dismiss",
								Style:    core.Style{Padding: core.All(4), CornerRadius: 6},
								Children: []core.Node{ui.Icon(lucide.X, 14, colors.Muted)},
							},
						},
					},
				},
			}
		},
	}
}
