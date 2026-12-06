// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package main

import (
	"image"
	"log"
	"math"

	"github.com/golang-gui/goui/core/geometry"
	"github.com/golang-gui/goui/core/signal"
	"github.com/golang-gui/goui/gui"
	"github.com/golang-gui/goui/platform/events"
	"github.com/golang-gui/goui/platform/graphics"
	"github.com/golang-gui/goui/ui"

	"coinmaker5000/stlview"
)

// areaView backs both cached drawing surfaces with gui.DrawingArea:
// kindViewport is the interactive 3D view, kindImage the fitted depth-map
// preview (its drop target is declared declaratively in main.go).
const (
	kindViewport = iota
	kindImage
)

type areaView struct {
	ui.ViewBase[areaView]
	m    *model
	kind int
}

func (m *model) viewportArea() *areaView {
	v := &areaView{m: m, kind: kindViewport}
	v.Self = v
	return v
}

func (m *model) imageArea() *areaView {
	v := &areaView{m: m, kind: kindImage}
	v.Self = v
	return v
}

func (v *areaView) Mount(ctx ui.BuildContext) gui.Widget {
	da := gui.NewDrawingArea(v.m.drawFunc(v.kind))
	handles := signal.Handles{
		da.ConnectShouldDraw(func(redraw *bool) {
			// The 3D pipeline is expensive: regenerate only when the model
			// changed or the area itself resized; veto unrelated window
			// invalidations (focus blinks, sibling repaints).
			*redraw = v.m.contentStale(v.kind, da.Rect().Size)
		}),
	}
	if v.kind == kindViewport {
		handles = append(handles, v.m.attachViewportControls(da)...)
	}
	v.m.setArea(v.kind, da)
	ctx.SetState(handles)
	return da
}

// Update needs nothing: the drawing closures read the shared model, and
// revision counters drive invalidation.
func (*areaView) Update(ui.BuildContext, gui.Widget) {}

func (v *areaView) Unmount(ctx ui.BuildContext, _ gui.Widget) {
	if handles, ok := ctx.State().(signal.Handles); ok {
		handles.Disconnect()
	}
	v.m.setArea(v.kind, nil)
}

func (m *model) setArea(kind int, da *gui.DrawingArea) {
	switch kind {
	case kindViewport:
		m.viewport = da
	case kindImage:
		m.imgArea = da
	}
}

func (m *model) stale(kind int) bool {
	if kind == kindViewport {
		return m.viewRev != m.viewDrawn
	}
	return m.imgRev != m.imgDrawn
}

// contentStale decides whether an area must regenerate its bitmap: the
// model changed, it never painted, or the area size no longer matches the
// last painted raster.
func (m *model) contentStale(kind int, size geometry.Size) bool {
	if kind == kindViewport {
		return m.viewAreaW == 0 || m.stale(kind) ||
			size.Width != m.viewAreaW || size.Height != m.viewAreaH
	}
	return m.imgAreaW == 0 || m.stale(kind) ||
		size.Width != m.imgAreaW || size.Height != m.imgAreaH
}

func (m *model) drawFunc(kind int) gui.DrawFunc {
	if kind == kindViewport {
		return m.drawViewport
	}
	return m.drawPreview
}

// drawViewport renders the current STL preview at the widget's physical
// pixel size and blits it, so the 3D view stays sharp on HiDPI displays.
// The buffer dimensions and blit rect are chosen so GOUI's painter sees a
// byte-exact 1:1 device-space copy: anything else falls into its scalar
// bilinear sampler (~70 ms for a Retina viewport).
func (m *model) drawViewport(p gui.Painter, size geometry.Size) {
	m.viewH = size.Height
	m.viewDrawn = m.viewRev
	m.viewAreaW, m.viewAreaH = size.Width, size.Height

	scale := p.PixelScale()
	if scale <= 0 || scale > 3 {
		scale = 1
	}
	pw, ph := int(math.Ceil(float64(size.Width*scale))), int(math.Ceil(float64(size.Height*scale)))
	if pw < 8 || ph < 8 {
		return
	}
	if m.viewBuf == nil || m.viewBuf.Bounds().Dx() != pw || m.viewBuf.Bounds().Dy() != ph {
		m.viewBuf = image.NewRGBA(image.Rect(0, 0, pw, ph))
	}
	stlview.RenderWithEnvironment(m.viewBuf, m.mesh, m.cam, stlview.ParseMaterial(m.material()), m.env)
	img, err := p.NewImage(m.viewBuf)
	if err != nil {
		log.Printf("coinui: viewport upload: %v", err)
		return
	}
	defer img.Destroy()
	// Device-aligned rect: pw/scale × ph/scale DIP maps to exactly pw×ph
	// device pixels — a 1:1 copy instead of a bilinear resample.
	p.DrawImage(geometry.Rectangle{
		Size: geometry.Size{Width: float32(pw) / scale, Height: float32(ph) / scale},
	}, img)
}

// drawPreview letterboxes the source depth map into the preview area.
// It also paints the drop-zone affordance: a faint dashed outline when no
// image is loaded, and a dashed blue outline with a translucent wash while
// a file drag from Finder/Explorer hovers the zone.
func (m *model) drawPreview(p gui.Painter, size geometry.Size) {
	m.imgDrawn = m.imgRev
	m.imgAreaW, m.imgAreaH = size.Width, size.Height
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	if src := m.srcImage; src != nil {
		sb := src.Bounds()
		sw, sh := float64(sb.Dx()), float64(sb.Dy())
		if sw > 0 && sh > 0 {
			scale := math.Min(float64(size.Width)/sw, float64(size.Height)/sh)
			w, h := float32(sw*scale), float32(sh*scale)
			img, err := p.NewImage(src)
			if err != nil {
				log.Printf("coinui: preview upload: %v", err)
				return
			}
			defer img.Destroy()
			p.DrawImage(geometry.Rectangle{
				Pos:  geometry.Point{X: (size.Width - w) / 2, Y: (size.Height - h) / 2},
				Size: geometry.Size{Width: w, Height: h},
			}, img)
		}
	}
	area := geometry.Rectangle{Size: size}
	inset := area.Insets(4, 4, 4, 4)
	if m.srcImage == nil {
		dashedRect(p, inset, 8, 6, 1.5, dropIdle)
	}
	if m.dragOver {
		p.DrawRect(area, 0, dropWash)
		dashedRect(p, inset, 8, 6, 2, dropAccent)
	}
}

// Drop-zone indicator colours (translucent so they sit over any preview).
var (
	dropIdle   = graphics.RGBA(130, 130, 130, 140)
	dropAccent = graphics.RGBA(70, 150, 255, 255)
	dropWash   = graphics.RGBA(70, 150, 255, 36)
)

// dashedRect strokes a dashed rectangle along rect, in DIP space: side
// segments of dashLength separated by gaps, centred on the rect edge.
func dashedRect(p gui.Painter, rect geometry.Rectangle, dashLength, gap, width float32, brush graphics.Color) {
	x0, y0 := rect.Pos.X, rect.Pos.Y
	x1, y1 := rect.Pos.X+rect.Size.Width, rect.Pos.Y+rect.Size.Height
	seg := func(a, b geometry.Point) { p.DrawLine(a, b, width, brush) }
	for x := x0; x < x1; x += dashLength + gap {
		e := min(x+dashLength, x1)
		seg(geometry.Point{X: x, Y: y0}, geometry.Point{X: e, Y: y0})
		seg(geometry.Point{X: x, Y: y1}, geometry.Point{X: e, Y: y1})
	}
	for y := y0; y < y1; y += dashLength + gap {
		e := min(y+dashLength, y1)
		seg(geometry.Point{X: x0, Y: y}, geometry.Point{X: x0, Y: e})
		seg(geometry.Point{X: x1, Y: y}, geometry.Point{X: x1, Y: e})
	}
}

// repaintViewport bumps the viewport revision and schedules a paint.
func (m *model) repaintViewport() {
	m.viewRev++
	if m.viewport != nil {
		m.viewport.RequestPaint()
	}
}

// repaintImage bumps the preview revision and schedules a paint.
func (m *model) repaintImage() {
	m.imgRev++
	if m.imgArea != nil {
		m.imgArea.RequestPaint()
	}
}

// attachViewportControls wires drag (orbit; Shift = pan) and wheel/pinch
// (zoom) to the 3D area.
func (m *model) attachViewportControls(da *gui.DrawingArea) signal.Handles {
	drag := gui.NewDragEventController()
	drag.SetThreshold(3)
	var last geometry.Point
	hb := drag.ConnectBegin(func(_ gui.EventContext, info gui.DragInfo) {
		last = info.Position
	})
	hu := drag.ConnectUpdate(func(_ gui.EventContext, info gui.DragInfo) {
		dx := float64(info.Position.X - last.X)
		dy := float64(info.Position.Y - last.Y)
		last = info.Position
		if info.Modifiers&events.ModifierShift != 0 {
			if mm := m.cam.MMPerPixel(float64(m.viewH)); mm > 0 {
				m.cam.Pan(dx*mm, dy*mm)
			}
		} else {
			m.cam.Orbit(dx*0.008, dy*0.008)
		}
		m.repaintViewport()
	})
	wheel := gui.NewWheelEventController()
	hw := wheel.ConnectScroll(func(_ gui.EventContext, info gui.WheelInfo) {
		d := float64(info.DeltaY)
		if info.Mode == events.WheelDeltaLine {
			d *= 16
		}
		m.cam.Zoom(math.Exp(-d * 0.01))
		m.repaintViewport()
	})
	da.AddEventController(drag)
	da.AddEventController(wheel)
	return signal.Handles{hb, hu, hw}
}
