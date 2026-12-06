// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/golang-gui/goui/ui"

	"coinmaker5000/coin"
	"coinmaker5000/stlview"
)

// regenDebounce is the idle window after the last image or setting change
// before the STL regenerates automatically.
const regenDebounce = 500 * time.Millisecond

// previewXYCap caps the mesh grid on the largest side used for the 3D view
// so software rendering stays responsive on dense meshes; the saved STL
// keeps the user's exact settings. Set above the default XYResolution so
// the preview mirrors what the user asked for; only HighQuality or
// unusually large settings get downsampled for display.
const previewXYCap = 640

// model owns application state. Everything except genSeq is touched only on
// the GUI thread; background goroutines post results back through app.Post.
type model struct {
	app ui.App

	// source image (GUI thread)
	srcBytes []byte
	srcImage image.Image
	srcName  string

	// form state
	diameterST    ui.State[string]
	backST        ui.State[string]
	maxHeightST   ui.State[string]
	rimST         ui.State[string]
	rimGradientST ui.State[string]
	cornerST      ui.State[string]
	holeST        ui.State[string]
	xyST          ui.State[string]
	zST           ui.State[string]
	invertST      ui.State[bool]
	highQST       ui.State[bool]
	materialST    ui.State[string]
	srcNameST     ui.State[string]
	statusST      ui.State[string]
	previewWarnST ui.State[string]

	// dragOver tracks a live Finder/Explorer file drag over the drop zone
	// (GUI thread only); drawPreview paints the dashed highlight from it.
	dragOver bool

	// genTimer debounces auto-regeneration: any image or setting change
	// restarts regenDebounce; Generate STL runs once the edits settle.
	genTimer *ui.Timer

	// generation output (GUI thread)
	stl    []byte
	mesh   *stlview.Mesh
	cam    stlview.Camera
	genSeq uint64

	// env holds the prefiltered .hdr panorama used by the brass material;
	// nil keeps the analytic brass. Written before the UI starts.
	env *stlview.Environment

	// viewport plumbing (GUI thread; nil while the area is unmounted)
	viewport  interface{ RequestPaint() }
	imgArea   interface{ RequestPaint() }
	viewRev   uint64
	viewDrawn uint64
	imgRev    uint64
	imgDrawn  uint64
	viewH     float32 // last viewport height in DIP (for pan scaling)
	viewBuf   *image.RGBA
	viewAreaW float32 // viewport size at the last paint (DIP)
	viewAreaH float32
	imgAreaW  float32 // image preview size at the last paint (DIP)
	imgAreaH  float32
}

func newModel() *model {
	m := &model{}
	d := defaultForm()
	m.diameterST = ui.MakeState(d["diameter"])
	m.backST = ui.MakeState(d["back"])
	m.maxHeightST = ui.MakeState(d["max"])
	m.rimST = ui.MakeState(d["rim"])
	m.rimGradientST = ui.MakeState(d["grad"])
	m.cornerST = ui.MakeState(d["corner"])
	m.holeST = ui.MakeState(d["hole"])
	m.xyST = ui.MakeState(d["xy"])
	m.zST = ui.MakeState(d["z"])
	m.invertST = ui.MakeState(false)
	m.highQST = ui.MakeState(false)
	m.materialST = ui.MakeState("clay")
	m.srcNameST = ui.MakeState("no image loaded")
	m.statusST = ui.MakeState("Load a PNG depth map; the STL regenerates automatically.")
	m.previewWarnST = ui.MakeState("")
	return m
}

func (m *model) setStatus(text string) { m.statusST.Set(text) }

// material returns the current material name (snapshot; drawing is outside
// any build scope).
func (m *model) material() string { return m.materialST.Peek() }

// openImage shows the OS-native open dialog and loads the chosen PNG.
func (m *model) openImage() {
	opts := ui.DialogOptions{
		Title:   "Open depth map",
		Filters: []ui.FileFilter{{Name: "PNG depth maps", Extensions: []string{"png"}}},
	}
	err := m.app.FileDialog().OpenFile("main", opts, func(acc []ui.FileAccess, err error) {
		defer func() {
			for _, a := range acc {
				_ = a.Close()
			}
		}()
		if err != nil {
			m.setStatus("Open failed: " + err.Error())
			return
		}
		if len(acc) == 0 {
			return // cancelled
		}
		path, err := acc[0].LocalPath()
		if err != nil {
			m.setStatus("Open failed: " + err.Error())
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			m.setStatus("Read failed: " + err.Error())
			return
		}
		m.loadImage(acc[0].Name(), data)
	})
	if err != nil {
		m.setStatus("Open failed: " + err.Error())
	}
}

// onDrop accepts PNG files dragged from Finder / Explorer.
func (m *model) onDrop(req *ui.DropRequest) {
	paths, ok := req.Data.Files()
	if !ok || len(paths) == 0 {
		log.Printf("coinui: drop offered no file list (format %q)", req.Format)
		return
	}
	for _, p := range paths {
		p = resolveDroppedPath(p)
		if !strings.EqualFold(filepath.Ext(p), ".png") {
			continue
		}
		req.Accepted = true
		m.loadImageFile(p)
		return
	}
	log.Printf("coinui: drop rejected non-PNG files: %v", paths)
	m.setStatus("Only PNG files can be dropped here")
}

// dragEnter/dragLeave run while a file drag from Finder (macOS) or Explorer
// (Windows) hovers the drop zone: they flip the dashed highlight drawn by
// drawPreview and show a matching hint.
func (m *model) dragEnter(*ui.DragMotion) {
	log.Printf("coinui: file drag entered drop zone")
	m.dragOver = true
	m.setStatus("Drop PNG to load it.")
	m.repaintImage()
}

func (m *model) dragLeave() {
	m.dragOver = false
	m.repaintImage()
}

// dragError surfaces drop-target setup failures instead of failing silently.
func (m *model) dragError(err error) {
	log.Printf("coinui: drop target error: %v", err)
	m.setStatus("Drop support unavailable: " + err.Error())
}

// loadImageFile loads a PNG depth map by path.
func (m *model) loadImageFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		m.setStatus("Read failed: " + err.Error())
		return
	}
	m.loadImage(filepath.Base(path), data)
}

// resolveDroppedPath repairs macOS file-reference URLs that Finder sometimes
// drags (file:///.file/id=<vol>.<file>, decoded as the pseudo-path
// "/.file/id=…"): the id is resolved to a real path via NSURL. Paths from
// Explorer drops and ordinary Finder drags pass through untouched.
func resolveDroppedPath(path string) string {
	if !strings.HasPrefix(path, "/.file/") {
		return path
	}
	resolved := resolveFileReferenceURL(path)
	if resolved == "" {
		log.Printf("coinui: cannot resolve dropped file-reference path %q", path)
		return path
	}
	log.Printf("coinui: resolved dropped file-reference path %q → %q", path, resolved)
	return resolved
}

// loadImage installs a new depth map and clears the 3D view (the previous
// STL no longer matches the source).
func (m *model) loadImage(name string, data []byte) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		m.setStatus("Not a readable PNG: " + err.Error())
		return
	}
	m.srcBytes = data
	m.srcImage = img
	m.srcName = name
	m.srcNameST.Set(name)
	m.stl = nil
	m.mesh = nil
	m.genSeq++
	m.repaintImage()
	m.repaintViewport()
	m.setStatus(fmt.Sprintf("Loaded %s (%d×%d).", name, img.Bounds().Dx(), img.Bounds().Dy()))
	m.scheduleGenerate()
	m.app.RequestUpdate()
}

// options builds coin.Options from the form; empty numeric fields mean
// “use the coin package default”.
func (m *model) options() (coin.Options, error) {
	floatField := func(st *ui.State[string], name string) (float64, error) {
		s := strings.TrimSpace(st.Peek())
		if s == "" {
			return 0, nil
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("%s must be a number ≥ 0 (got %q)", name, s)
		}
		return v, nil
	}
	intField := func(st *ui.State[string], name string) (int, error) {
		s := strings.TrimSpace(st.Peek())
		if s == "" {
			return 0, nil
		}
		v, err := strconv.Atoi(s)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("%s must be a whole number (got %q)", name, s)
		}
		return v, nil
	}

	var err error
	var opts coin.Options
	if opts.DiameterMM, err = floatField(&m.diameterST, "Diameter"); err != nil {
		return opts, err
	}
	if opts.BackThicknessMM, err = floatField(&m.backST, "Back thickness"); err != nil {
		return opts, err
	}
	if opts.MaxHeightMM, err = floatField(&m.maxHeightST, "Max relief"); err != nil {
		return opts, err
	}
	rim, err := floatField(&m.rimST, "Rim width")
	if err != nil {
		return opts, err
	}
	opts.RimWidthMM = coin.Float64(rim)
	grad, err := floatField(&m.rimGradientST, "Rim gradient")
	if err != nil {
		return opts, err
	}
	opts.RimGradientMM = coin.Float64(grad)
	if opts.CornerRadiusMM, err = floatField(&m.cornerST, "Corner radius"); err != nil {
		return opts, err
	}
	if opts.HoleDiameterMM, err = floatField(&m.holeST, "Hole diameter"); err != nil {
		return opts, err
	}
	if opts.XYResolution, err = intField(&m.xyST, "XY resolution"); err != nil {
		return opts, err
	}
	if opts.ZResolution, err = intField(&m.zST, "Z resolution"); err != nil {
		return opts, err
	}
	opts.Invert = m.invertST.Peek()
	opts.HighQuality = m.highQST.Peek()
	return opts, nil
}

// watchSettings connects every image-affecting setting to the debounce
// timer, so edits regenerate the STL automatically. Call once after the
// app (and its timer) exist.
func (m *model) watchSettings() {
	for _, st := range []*ui.State[string]{
		&m.diameterST, &m.backST, &m.maxHeightST, &m.rimST, &m.rimGradientST,
		&m.cornerST, &m.holeST, &m.xyST, &m.zST,
	} {
		st.Connect(m.scheduleGenerate)
	}
	for _, st := range []*ui.State[bool]{&m.invertST, &m.highQST} {
		st.Connect(m.scheduleGenerate)
	}
}

// scheduleGenerate (re)starts the debounce window: generation runs
// regenDebounce after the most recent change.
func (m *model) scheduleGenerate() {
	if m.genTimer == nil {
		return // UI not up yet
	}
	m.genTimer.Stop()
	m.genTimer.StartOnce(regenDebounce)
}

// generate regenerates the STL in the background and refreshes the 3D view.
func (m *model) generate() {
	if len(m.srcBytes) == 0 {
		m.setStatus("Load a depth map first.")
		return
	}
	opts, err := m.options()
	if err != nil {
		m.setStatus("Check the settings: " + err.Error())
		return
	}
	m.setStatus("Generating…")
	m.genSeq++
	seq := m.genSeq

	go func() {
		var full bytes.Buffer
		if err := coin.Generate(bytes.NewReader(m.srcBytes), &full, opts); err != nil {
			m.app.Post(func() {
				if seq == m.genSeq {
					m.setStatus("Generate failed: " + err.Error())
					m.previewWarnST.Set("")
				}
			})
			return
		}
		stl := full.Bytes()

		// Keep the interactive preview light for very dense meshes; the
		// saved STL keeps the user's exact settings. Warn (in the UI) which
		// dimensions the preview had to reduce: XY is capped at
		// previewXYCap samples, and high-quality's full per-pixel Z
		// precision is replaced by the Z-resolution steps.
		preview, warn := stl, ""
		if stlview.TriangleCount(stl) > previewXYCap*previewXYCap*4 {
			popts := opts
			popts.HighQuality = false
			if popts.XYResolution > previewXYCap || popts.XYResolution <= 0 {
				popts.XYResolution = previewXYCap
			}
			var buf bytes.Buffer
			if coin.Generate(bytes.NewReader(m.srcBytes), &buf, popts) == nil {
				preview = buf.Bytes()
				xyWant := opts.XYResolution
				if xyWant <= 0 {
					xyWant = coin.DefaultXYResolution
				}
				if opts.HighQuality { // high quality ignores XY: source pixels
					if cfg, err := png.DecodeConfig(bytes.NewReader(m.srcBytes)); err == nil {
						xyWant = max(cfg.Width, cfg.Height)
					}
				}
				xyGot := popts.XYResolution
				if xyGot <= 0 {
					xyGot = coin.DefaultXYResolution
				}
				warn = fmt.Sprintf("⚠ viewport reduced for interactivity: XY %d → %d samples.", xyWant, xyGot)
				if opts.HighQuality {
					zGot := popts.ZResolution
					if zGot <= 0 {
						zGot = coin.DefaultZResolution
					}
					warn += fmt.Sprintf(" Z: full precision → %d steps.", zGot)
				}
				warn += " The saved STL keeps your settings."
			}
		}
		mesh, perr := stlview.ParseSTL(preview)

		m.app.Post(func() {
			if seq != m.genSeq {
				return
			}
			m.stl = stl
			m.mesh = mesh
			if perr != nil {
				log.Printf("coinui: preview mesh: %v", perr)
			}
			m.cam = stlview.NewCamera(mesh)
			m.setStatus("STL updated.")
			m.previewWarnST.Set(warn)
			m.repaintViewport()
			m.app.RequestUpdate()
		})
	}()
}

// saveSTL writes the generated STL through the OS-native save dialog.
func (m *model) saveSTL() {
	if m.stl == nil {
		m.setStatus("Nothing to save yet — load a depth map first.")
		return
	}
	opts := ui.DialogOptions{
		Title:       "Save STL",
		DefaultName: m.stlFileName(),
		Filters:     []ui.FileFilter{{Name: "STL mesh (binary)", Extensions: []string{"stl"}}},
	}
	err := m.app.FileDialog().SaveFile("main", opts, func(acc []ui.FileAccess, err error) {
		defer func() {
			for _, a := range acc {
				_ = a.Close()
			}
		}()
		if err != nil {
			m.setStatus("Save failed: " + err.Error())
			return
		}
		if len(acc) == 0 {
			return // cancelled
		}
		path, err := acc[0].LocalPath()
		if err != nil {
			m.setStatus("Save failed: " + err.Error())
			return
		}
		if err := os.WriteFile(path, m.stl, 0o644); err != nil {
			m.setStatus("Save failed: " + err.Error())
			return
		}
		m.setStatus("Saved " + path)
	})
	if err != nil {
		m.setStatus("Save failed: " + err.Error())
	}
}
