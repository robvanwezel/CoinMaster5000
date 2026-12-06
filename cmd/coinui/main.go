// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

// Command coinui is the CoinMaker5000 desktop UI: load a PNG depth map,
// tune the coin options, regenerate the STL, inspect it in an interactive
// 3D view, and save it to disk. Pure Go: builds with CGO_ENABLED=0.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/layout"
	"github.com/golang-gui/goui/theme/modern"
	"github.com/golang-gui/goui/ui"
	wui "github.com/golang-gui/goui/widgets/ui"

	"coinmaker5000/coin"
	"coinmaker5000/stlview"
)

func main() {
	openPath := flag.String("open", "", "optional PNG depth map to load on startup (then auto-generate)")
	hdrPath := flag.String("hdr", defaultEnvHDR, "Radiance .hdr panorama for brass reflections ('' disables)")
	flag.Parse()

	m := newModel()
	m.env = loadEnv(*hdrPath)
	loaded := false
	err := ui.Run("com.coinmaker5000.coinui", func(app ui.App) ui.RootView {
		m.app = app
		if m.genTimer == nil {
			// Debounce timer for auto-regeneration; started fresh on each
			// change via scheduleGenerate, so arm it once in the stopped state.
			m.genTimer = app.TimeoutFunc(regenDebounce, m.generate)
			m.genTimer.Stop()
			m.watchSettings()
		}
		if *openPath != "" && !loaded {
			loaded = true
			app.TimeoutFunc(150*time.Millisecond, func() {
				m.loadImageFile(*openPath) // schedules the first generate
			})
		}
		return ui.Root().
			StyleSheet(modern.FromSettings(app.Settings())).
			Windows(m.window())
	})
	if err != nil {
		log.Fatal(err)
	}
}

// defaultEnvHDR is the bundled Radiance panorama used for brass
// reflections (Polyhaven “Industrial Pipe and Valve 01”, 2k).
const defaultEnvHDR = "assets/environment.hdr"

// loadEnv decodes and pre-filters the .hdr panorama; a missing or broken
// file falls back to the analytic brass look. Candidates resolve relative
// to the working directory first, then next to the executable.
func loadEnv(path string) *stlview.Environment {
	if path == "" {
		return nil
	}
	tries := []string{path}
	if exe, err := os.Executable(); err == nil {
		tries = append(tries, filepath.Join(filepath.Dir(exe), path))
	}
	for _, p := range tries {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		env, err := stlview.NewEnvironment(data)
		if err != nil {
			log.Printf("coinui: environment %s: %v", p, err)
			return nil
		}
		return env
	}
	log.Printf("coinui: no environment .hdr at %s; brass uses analytic reflections", path)
	return nil
}

// window declares the two-panel layout: depth map + settings on the left,
// interactive 3D view on the right. The split divider makes the whole
// window responsive; both panes reflow as it resizes.
func (m *model) window() ui.WindowView {
	left := ui.ScrollView(m.leftPanel()).Direction(ui.ScrollVertical)
	return ui.Window("main").
		Title("CoinMaker5000").
		Size(1200, 780).
		MinSize(780, 520).
		Center(true).
		Content(
			wui.HSplit(left, m.rightPanel()).StartSize(380).HandleSize(8),
		)
}

func (m *model) leftPanel() ui.View {
	return ui.VBox(
		ui.Label("Depth map"),
		m.dropZone(),
		ui.HBox(
			ui.Button("Open PNG…").OnClick(m.openImage),
			ui.Label().BindText(&m.srcNameST).MainWeight(1),
		).Spacing(8),

		ui.Label("Coin settings"),
		m.field("Diameter (mm)", "largest XY size; 0 uses the library default", &m.diameterST),
		m.field("Back thickness (mm)", "base slab under the relief", &m.backST),
		m.field("Max relief (mm)", "extra height at full white", &m.maxHeightST),
		m.field("Rim width (mm)", "raised outer band; 0 = no rim", &m.rimST),
		m.field("Rim gradient (mm)", "blend width inside the rim", &m.rimGradientST),
		m.field("Corner radius (mm)", "0 = circular coin, >0 = rounded rect", &m.cornerST),
		m.field("Hole diameter (mm)", "hole near the top edge; 0 = none", &m.holeST),
		m.field("XY resolution", "mesh samples on the largest side", &m.xyST),
		m.field("Z resolution", "discrete height steps", &m.zST),

		ui.HBox(
			wui.CheckButton("Invert depth").
				Checked(m.invertST.Peek()).
				OnChange(func(st wui.CheckState) { m.invertST.Set(st == wui.CheckChecked) }),
			wui.CheckButton("High quality").
				Checked(m.highQST.Peek()).
				OnChange(func(st wui.CheckState) { m.highQST.Set(st == wui.CheckChecked) }),
		).Spacing(16),

		ui.Label().BindText(&m.statusST).Style(modern.MutedText).
			WrapMode(ui.WrapWordChar),
		ui.Label().BindText(&m.previewWarnST).Style(modern.Warning).
			WrapMode(ui.WrapWordChar),
	).Spacing(10).Padding(14).
		// VBox cross-align defaults to start; the drawing areas have no
		// natural width and must stretch to the panel.
		CrossAlign(layout.CrossStretch)
}

// dropZone is the depth-map preview plus its drop affordance. While no PNG
// is loaded, a centred hint floats over the dashed card (drawn by
// drawPreview); loadImage's RequestUpdate rebuild drops the hint. The drop
// target sits on the Overlay so a drop directly onto the hint text still
// bubbles to it.
func (m *model) dropZone() ui.View {
	zone := ui.Overlay(
		m.imageArea().
			MinHeight(240).MaxHeight(380).
			Style(modern.Card),
	)
	if m.srcImage == nil {
		zone.Overlays(ui.OverlayItem(
			ui.Label("Drag a PNG depth map here\nor click [Open PNG…] below").
				Style(modern.MutedText).
				WrapMode(ui.WrapWordChar),
		).OnPosition(func(available, size geometry.Size, position *geometry.Point) {
			position.X = (available.Width - size.Width) / 2
			position.Y = (available.Height - size.Height) / 2
		}))
	}
	return zone.DropTarget(ui.DropTarget(ui.DragFormatFiles).
		OnEnter(m.dragEnter).
		OnLeave(m.dragLeave).
		OnDrop(m.onDrop).
		OnError(m.dragError))
}

func (m *model) rightPanel() ui.View {
	return ui.VBox(
		ui.HBox(
			ui.Label("Material"),
			ui.Build(m.materialRow),
			ui.Label(" ").MainWeight(1),
			// Primary (accent) style so the main action stands out; disabled
			// until a generate has produced an STL to write.
			ui.Button().
				Content(ui.Label("Save STL…").Style(modern.PrimaryContent)).
				Style(modern.Primary).
				Enabled(m.stl != nil).
				OnClick(m.saveSTL),
		).Spacing(10),
		m.viewportArea().MainWeight(1).MinHeight(220),
		ui.HBox(
			ui.Label("Drag to rotate · Shift-drag to pan · scroll or trackpad pinch to zoom").
				Style(modern.MutedText).MainWeight(1),
			ui.Build(m.meshInfo),
		).Spacing(10),
	).Spacing(10).Padding(14).
		CrossAlign(layout.CrossStretch)
}

// materialRow renders the mutually exclusive material buttons (clay, brass,
// wireframe). It reads materialST so changing it rebuilds just this row.
func (m *model) materialRow() ui.View {
	current := m.materialST.Get()
	button := func(label, name string) ui.View {
		return wui.CheckButton(label).
			Appearance(wui.CheckAppearanceButton).
			Checked(current == name).
			OnChange(func(st wui.CheckState) {
				checked := st == wui.CheckChecked
				if checked == (m.materialST.Peek() == name) {
					return
				}
				if checked {
					m.materialST.Set(name)
					m.repaintViewport()
				} else {
					// A click unchecked the active button: keep it selected.
					m.materialST.Set(m.materialST.Peek())
				}
			})
	}
	return wui.CheckButtonGroup(ui.HBox(
		button("Clay", "clay"),
		button("Brass", "brass"),
		button("Wireframe", "wire"),
	).Spacing(6))
}

// meshInfo shows STL size and facet count for the current generation.
func (m *model) meshInfo() ui.View {
	if m.stl == nil {
		return ui.Label("no STL yet").Style(modern.MutedText)
	}
	kb := float64(len(m.stl)) / 1024
	return ui.Label(fmt.Sprintf("%s STL · %s triangles",
		fmtKB(kb), strconv.Itoa(stlview.TriangleCount(m.stl)))).
		Style(modern.MutedText)
}

func (m *model) field(label, tooltip string, st *ui.State[string]) ui.View {
	return ui.HBox(
		ui.Label(label).MainWeight(1).Tooltip(tooltip),
		ui.TextInput().BindText(st).MinWidth(64).MaxWidth(96),
	).Spacing(8)
}

func fmtKB(kb float64) string {
	if kb >= 1024 {
		return fmt.Sprintf("%.1f MB", kb/1024)
	}
	return fmt.Sprintf("%.0f KB", kb)
}

// defaultForm seeds the form from the coin package consts so the UI mirrors
// the library defaults instead of hardcoding separate numbers.
func defaultForm() map[string]string {
	return map[string]string{
		"diameter": strconv.FormatFloat(coin.CoinDiameterMM, 'g', -1, 64),
		"back":     strconv.FormatFloat(coin.CoinBackThicknessMM, 'g', -1, 64),
		"max":      strconv.FormatFloat(coin.CoinMaxHeightMM, 'g', -1, 64),
		"rim":      strconv.FormatFloat(coin.CoinRimWidthMM, 'g', -1, 64),
		"grad":     strconv.FormatFloat(coin.CoinRimGradientMM, 'g', -1, 64),
		"corner":   "0",
		"hole":     "0",
		"xy":       strconv.Itoa(coin.DefaultXYResolution),
		"z":        strconv.Itoa(coin.DefaultZResolution),
	}
}

// stlFileName derives the suggested save name from the source image.
func (m *model) stlFileName() string {
	if m.srcName == "" {
		return "coin.stl"
	}
	return strings.TrimSuffix(m.srcName, filepath.Ext(m.srcName)) + ".stl"
}
