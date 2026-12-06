// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

// Package coin converts a PNG depth map into a coin-shaped STL mesh.
package coin

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/png" // register PNG decoder
	"io"
	"math"
	"os"
)

// Physical dimensions of the generated coin (millimetres).
// Change these to resize future exports without touching mesh logic.
const (
	// CoinDiameterMM is the size of the largest XY dimension.
	// Circular mode: cylinder diameter. Rounded-rect mode: longer side.
	CoinDiameterMM = 40.0

	// CoinBackThicknessMM is the base slab thickness under the relief.
	// Black pixels sit at this height; white pixels reach
	// CoinBackThicknessMM + CoinMaxHeightMM.
	CoinBackThicknessMM = 2.0

	// CoinMaxHeightMM is the additional Z relief for a fully white pixel.
	// Fully black pixels add 0 mm on top of the back thickness.
	CoinMaxHeightMM = 0.85

	// CoinRimWidthMM is the default raised outer rim width, measured inward
	// from the coin edge. The rim is always at full height
	// (BackThickness + MaxHeight). Set Options.RimWidthMM to 0 to disable.
	CoinRimWidthMM = 1.0

	// CoinRimGradientMM is the default width of the blend band just inside the
	// rim, where height falls from full height down to the back thickness.
	// Final Z is max(image, gradient). Set Options.RimGradientMM to 0 to disable.
	CoinRimGradientMM = 1.0

	// DefaultHoleTopOffsetMM is the gap from the top outer edge to the top of
	// the hole when the rim is disabled. When the rim is enabled, the hole
	// sits directly below the rim (offset = rim width).
	DefaultHoleTopOffsetMM = 1.0

	// DefaultXYResolution is the max grid size along the largest XY dimension
	// in normal (non–high-quality) mode. The smaller dimension is scaled to
	// keep square pixels.
	DefaultXYResolution = 512

	// DefaultZResolution is the number of discrete height steps in normal mode
	// for the relief above the back thickness (full white → MaxHeightMM).
	DefaultZResolution = 128
)

// Options controls mesh generation. Zero or negative fields use the package consts
// unless noted otherwise.
type Options struct {
	DiameterMM      float64 // default: CoinDiameterMM
	BackThicknessMM float64 // default: CoinBackThicknessMM
	MaxHeightMM     float64 // default: CoinMaxHeightMM

	// RimWidthMM is the raised outer rim width in millimetres.
	// nil → CoinRimWidthMM; pointer to 0 → no rim; pointer to >0 → that width.
	RimWidthMM *float64

	// RimGradientMM is the inward blend width from the rim into the content.
	// nil → CoinRimGradientMM; pointer to 0 → no gradient; pointer to >0 → that width.
	// Only applied when the rim is enabled. Z = max(image, gradient).
	RimGradientMM *float64

	// CornerRadiusMM is the inner corner radius for a rounded rectangle.
	// 0 (default) → circular coin. >0 → rounded rect preserving image aspect;
	// DiameterMM is the longest side.
	CornerRadiusMM float64

	// HoleDiameterMM is the diameter of a centred-horizontally hole near the
	// top edge. 0 (default) → no hole.
	HoleDiameterMM float64

	// Invert flips depth before meshing (white↔black), so dark areas become
	// raised and light areas sit at the back thickness.
	Invert bool

	// HighQuality keeps one mesh sample per source pixel and full Z precision.
	// When false (default), the depth map is resampled to at most
	// XYResolution samples across the largest dimension and Z is quantized to
	// ZResolution levels.
	HighQuality bool

	// XYResolution caps the grid size along the largest XY dimension when
	// HighQuality is false. Zero uses DefaultXYResolution.
	XYResolution int

	// ZResolution is the number of height quantization steps when HighQuality
	// is false. Zero uses DefaultZResolution.
	ZResolution int
}

// Float64 returns a pointer to v for optional Options fields such as RimWidthMM.
func Float64(v float64) *float64 { return &v }

func (o Options) withDefaults() Options {
	if o.DiameterMM <= 0 {
		o.DiameterMM = CoinDiameterMM
	}
	if o.BackThicknessMM <= 0 {
		o.BackThicknessMM = CoinBackThicknessMM
	}
	if o.MaxHeightMM <= 0 {
		o.MaxHeightMM = CoinMaxHeightMM
	}
	if o.XYResolution <= 0 {
		o.XYResolution = DefaultXYResolution
	}
	if o.ZResolution <= 0 {
		o.ZResolution = DefaultZResolution
	}
	if o.CornerRadiusMM < 0 {
		o.CornerRadiusMM = 0
	}
	if o.HoleDiameterMM < 0 {
		o.HoleDiameterMM = 0
	}
	return o
}

// rimWidth returns the effective rim width and whether rim generation is enabled.
func (o Options) rimWidth() (float64, bool) {
	if o.RimWidthMM == nil {
		return CoinRimWidthMM, CoinRimWidthMM > 0
	}
	w := *o.RimWidthMM
	if w <= 0 {
		return 0, false
	}
	return w, true
}

// rimGradient returns the effective inward rim-blend width in millimetres.
func (o Options) rimGradient() float64 {
	if o.RimGradientMM == nil {
		if CoinRimGradientMM > 0 {
			return CoinRimGradientMM
		}
		return 0
	}
	if *o.RimGradientMM <= 0 {
		return 0
	}
	return *o.RimGradientMM
}

// GenerateFile reads a PNG depth map from pngPath and writes an STL to stlPath.
func GenerateFile(pngPath, stlPath string, opts Options) error {
	f, err := os.Open(pngPath)
	if err != nil {
		return fmt.Errorf("open PNG: %w", err)
	}
	defer f.Close()

	out, err := os.Create(stlPath)
	if err != nil {
		return fmt.Errorf("create STL: %w", err)
	}
	defer func() {
		_ = out.Close()
	}()

	if err := Generate(f, out, opts); err != nil {
		return err
	}
	return out.Close()
}

// Generate reads a PNG depth map from r and writes a binary STL to w.
//
// Supported inputs: any PNG that Go's image/png can decode, including 8-bit
// colour/grayscale and 16-bit grayscale. Luminance is used as relief depth
// (white = BackThickness + MaxHeight, black = BackThickness).
func Generate(r io.Reader, w io.Writer, opts Options) error {
	opts = opts.withDefaults()

	img, _, err := image.Decode(r)
	if err != nil {
		return fmt.Errorf("decode PNG: %w", err)
	}

	mesh := buildCoinMesh(img, opts)
	if len(mesh.triangles) == 0 {
		return fmt.Errorf("no triangles generated (image too small or fully outside shape)")
	}

	return writeBinarySTL(w, mesh)
}

type vec3 struct{ x, y, z float64 }

type triangle struct{ a, b, c vec3 }

type mesh struct {
	triangles []triangle
}

func (m *mesh) add(a, b, c vec3) {
	abx, aby, abz := b.x-a.x, b.y-a.y, b.z-a.z
	acx, acy, acz := c.x-a.x, c.y-a.y, c.z-a.z
	nx := aby*acz - abz*acy
	ny := abz*acx - abx*acz
	nz := abx*acy - aby*acx
	if nx*nx+ny*ny+nz*nz < 1e-24 {
		return
	}
	m.triangles = append(m.triangles, triangle{a, b, c})
}

func depth01(c color.Color) float64 {
	// RGBA() always returns 16-bit channels in [0, 65535], so 8-bit and
	// 16-bit sources share the same path.
	r, g, b, _ := c.RGBA()
	const max = 65535.0
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / max
}

func quantize01(v float64, steps int) float64 {
	if steps <= 1 {
		if v >= 0.5 {
			return 1
		}
		return 0
	}
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return math.Round(v*float64(steps)) / float64(steps)
}

// sampleDepth bilinearly samples luminance in normalized image coords [0,1]×[0,1].
func sampleDepth(img image.Image, u, v float64) float64 {
	bounds := img.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0
	}
	if w == 1 && h == 1 {
		return depth01(img.At(bounds.Min.X, bounds.Min.Y))
	}

	xf := u * float64(w-1)
	yf := v * float64(h-1)
	x0 := int(math.Floor(xf))
	y0 := int(math.Floor(yf))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x0 > w-1 {
		x0 = w - 1
	}
	if y0 > h-1 {
		y0 = h - 1
	}
	x1 := x0 + 1
	y1 := y0 + 1
	if x1 > w-1 {
		x1 = w - 1
	}
	if y1 > h-1 {
		y1 = h - 1
	}
	tx := xf - float64(x0)
	ty := yf - float64(y0)

	d00 := depth01(img.At(bounds.Min.X+x0, bounds.Min.Y+y0))
	d10 := depth01(img.At(bounds.Min.X+x1, bounds.Min.Y+y0))
	d01 := depth01(img.At(bounds.Min.X+x0, bounds.Min.Y+y1))
	d11 := depth01(img.At(bounds.Min.X+x1, bounds.Min.Y+y1))
	return d00*(1-tx)*(1-ty) + d10*tx*(1-ty) + d01*(1-tx)*ty + d11*tx*ty
}

type sample struct {
	inside bool
	top    vec3
	bot    vec3
}

// shape describes the outer solid and the content region (inside the rim)
// used for depth-map UVs.
type shape struct {
	circular bool
	halfW    float64 // outer half-width (circle: radius)
	halfH    float64 // outer half-height (circle: radius)
	corner   float64 // outer corner radius (rect only)

	// Content region: image maps into this area (inside the rim).
	contentHalfW float64
	contentHalfH float64
	contentCorn  float64 // circle: unused; rect: inset corner
	contentR     float64 // circle only: content radius

	holeCX, holeCY, holeR float64
	holeEnabled           bool
}

func buildShape(srcW, srcH int, opts Options) shape {
	rimWidth, rimEnabled := opts.rimWidth()
	if !rimEnabled {
		rimWidth = 0
	}

	var s shape
	if opts.CornerRadiusMM > 0 {
		s.circular = false
		if srcW >= srcH {
			s.halfW = opts.DiameterMM / 2
			s.halfH = opts.DiameterMM * float64(srcH) / float64(srcW) / 2
		} else {
			s.halfH = opts.DiameterMM / 2
			s.halfW = opts.DiameterMM * float64(srcW) / float64(srcH) / 2
		}
		s.corner = opts.CornerRadiusMM
		if s.corner > s.halfW {
			s.corner = s.halfW
		}
		if s.corner > s.halfH {
			s.corner = s.halfH
		}
		s.contentHalfW = s.halfW - rimWidth
		s.contentHalfH = s.halfH - rimWidth
		if s.contentHalfW < 0 {
			s.contentHalfW = 0
		}
		if s.contentHalfH < 0 {
			s.contentHalfH = 0
		}
		s.contentCorn = s.corner - rimWidth
		if s.contentCorn < 0 {
			s.contentCorn = 0
		}
	} else {
		s.circular = true
		r := opts.DiameterMM / 2
		s.halfW, s.halfH = r, r
		s.contentR = r - rimWidth
		if s.contentR < 0 {
			s.contentR = 0
		}
		s.contentHalfW, s.contentHalfH = s.contentR, s.contentR
	}

	if opts.HoleDiameterMM > 0 {
		s.holeEnabled = true
		s.holeR = opts.HoleDiameterMM / 2
		s.holeCX = 0
		offset := DefaultHoleTopOffsetMM
		if rimEnabled {
			offset = rimWidth
		}
		// Top of hole sits offset below the outer top edge.
		s.holeCY = s.halfH - offset - s.holeR
	}
	return s
}

func (s shape) contains(x, y float64) bool {
	if s.holeEnabled {
		dx, dy := x-s.holeCX, y-s.holeCY
		if dx*dx+dy*dy <= s.holeR*s.holeR+1e-9 {
			return false
		}
	}
	if s.circular {
		return x*x+y*y <= s.halfW*s.halfW+1e-9
	}
	return inRoundedRect(x, y, s.halfW, s.halfH, s.corner)
}

func (s shape) inContent(x, y float64) bool {
	if s.circular {
		return x*x+y*y <= s.contentR*s.contentR+1e-9
	}
	return inRoundedRect(x, y, s.contentHalfW, s.contentHalfH, s.contentCorn)
}

// contentEdgeDistInside is how far (mm) a point lies inside the content
// boundary. Negative means outside the content region.
func (s shape) contentEdgeDistInside(x, y float64) float64 {
	if s.circular {
		return s.contentR - math.Hypot(x, y)
	}
	return -sdRoundedRect(x, y, s.contentHalfW, s.contentHalfH, s.contentCorn)
}

func inRoundedRect(x, y, halfW, halfH, corner float64) bool {
	ax, ay := math.Abs(x), math.Abs(y)
	if ax > halfW+1e-9 || ay > halfH+1e-9 {
		return false
	}
	if corner <= 1e-12 {
		return true
	}
	// Inside the axis-aligned core (excluding corner squares).
	if ax <= halfW-corner+1e-9 || ay <= halfH-corner+1e-9 {
		return true
	}
	// Corner quarter-circles.
	cx, cy := halfW-corner, halfH-corner
	dx, dy := ax-cx, ay-cy
	return dx*dx+dy*dy <= corner*corner+1e-9
}

// sdRoundedRect is a signed distance to a rounded rectangle (negative inside).
func sdRoundedRect(x, y, halfW, halfH, corner float64) float64 {
	if corner < 0 {
		corner = 0
	}
	if corner > halfW {
		corner = halfW
	}
	if corner > halfH {
		corner = halfH
	}
	ax, ay := math.Abs(x), math.Abs(y)
	qx := ax - halfW + corner
	qy := ay - halfH + corner
	outside := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - corner
}

// contentUV maps a point in the content region to image UVs [0,1]².
// Circular mode keeps the legacy shorter-side → content-diameter mapping.
// Rounded-rect mode maps the content AABB to the full image.
func (s shape) contentUV(x, y float64, srcW, srcH int) (u, v float64) {
	if s.circular {
		span := 2 * s.contentR
		if span < 1e-12 {
			return 0.5, 0.5
		}
		// Shorter image side spans the content diameter; same mm/pixel on both axes.
		if srcH <= srcW {
			u = 0.5 + x/span*float64(srcH)/float64(srcW)
			v = 0.5 - y/span
		} else {
			u = 0.5 + x/span
			v = 0.5 - y/span*float64(srcW)/float64(srcH)
		}
		return clamp01(u), clamp01(v)
	}
	if s.contentHalfW < 1e-12 || s.contentHalfH < 1e-12 {
		return 0.5, 0.5
	}
	u = (x + s.contentHalfW) / (2 * s.contentHalfW)
	v = (s.contentHalfH - y) / (2 * s.contentHalfH)
	return clamp01(u), clamp01(v)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func meshGridSize(srcW, srcH int, opts Options) (w, h int) {
	if opts.HighQuality {
		return srcW, srcH
	}
	long := srcW
	if srcH > srcW {
		long = srcH
	}
	if long <= opts.XYResolution {
		return srcW, srcH
	}
	scale := float64(opts.XYResolution) / float64(long)
	w = int(math.Round(float64(srcW) * scale))
	h = int(math.Round(float64(srcH) * scale))
	if w < 2 {
		w = 2
	}
	if h < 2 {
		h = 2
	}
	return w, h
}

func buildCoinMesh(img image.Image, opts Options) mesh {
	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW < 2 || srcH < 2 {
		return mesh{}
	}

	w, h := meshGridSize(srcW, srcH, opts)
	shp := buildShape(srcW, srcH, opts)
	_, rimEnabled := opts.rimWidth()
	gradW := 0.0
	if rimEnabled {
		gradW = opts.rimGradient()
	}
	maxZ := opts.BackThicknessMM + opts.MaxHeightMM
	backZ := opts.BackThicknessMM

	// Physical extent of the outer shape; square pixels via matching aspect.
	var x0, xStep, y0, yStep float64
	if shp.circular {
		// Shorter mesh side maps onto the outer diameter (legacy circular crop).
		span := w
		if h < w {
			span = h
		}
		if span < 2 {
			return mesh{}
		}
		scale := opts.DiameterMM / float64(span-1)
		cx := float64(w-1) / 2
		cy := float64(h-1) / 2
		x0, y0 = -cx*scale, cy*scale
		xStep, yStep = scale, -scale
	} else {
		if w < 2 || h < 2 {
			return mesh{}
		}
		x0 = -shp.halfW
		y0 = shp.halfH
		xStep = (2 * shp.halfW) / float64(w-1)
		yStep = -(2 * shp.halfH) / float64(h-1)
	}

	grid := make([][]sample, h)
	for j := 0; j < h; j++ {
		grid[j] = make([]sample, w)
		y := y0 + float64(j)*yStep
		for i := 0; i < w; i++ {
			x := x0 + float64(i)*xStep
			if !shp.contains(x, y) {
				continue
			}
			var z float64
			if rimEnabled && !shp.inContent(x, y) {
				z = maxZ
			} else {
				u, v := shp.contentUV(x, y, srcW, srcH)
				d := sampleDepth(img, u, v)
				if opts.Invert {
					d = 1 - d
				}
				if !opts.HighQuality {
					d = quantize01(d, opts.ZResolution)
				}
				imgZ := backZ + d*opts.MaxHeightMM
				z = imgZ
				if gradW > 0 {
					edgeDist := shp.contentEdgeDistInside(x, y)
					if edgeDist >= 0 && edgeDist < gradW {
						t := edgeDist / gradW // 0 at rim → 1 at inner end of blend
						gradZ := maxZ*(1-t) + backZ*t
						if gradZ > z {
							z = gradZ
						}
					}
				}
			}
			grid[j][i] = sample{
				inside: true,
				top:    vec3{x, y, z},
				bot:    vec3{x, y, 0},
			}
		}
	}

	var m mesh

	// Top (+Z) and bottom (−Z) surfaces from fully-inside quads.
	for j := 0; j < h-1; j++ {
		for i := 0; i < w-1; i++ {
			a := grid[j][i]
			b := grid[j][i+1]
			c := grid[j+1][i+1]
			d := grid[j+1][i]
			if !(a.inside && b.inside && c.inside && d.inside) {
				continue
			}
			// Top (+Z): CCW when viewed from above.
			m.add(a.top, d.top, c.top)
			m.add(a.top, c.top, b.top)
			// Bottom (−Z): opposite winding.
			m.add(a.bot, c.bot, d.bot)
			m.add(a.bot, b.bot, c.bot)
		}
	}

	// Vertical walls on every boundary edge (outer perimeter and holes).
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			if !grid[j][i].inside {
				continue
			}
			if i+1 < w && grid[j][i+1].inside {
				above := j > 0 && grid[j-1][i].inside && grid[j-1][i+1].inside
				below := j+1 < h && grid[j+1][i].inside && grid[j+1][i+1].inside
				if above != below {
					// Outside is toward −j (larger Y) when !above.
					midX := (grid[j][i].top.x + grid[j][i+1].top.x) / 2
					midY := (grid[j][i].top.y + grid[j][i+1].top.y) / 2
					outX, outY := 0.0, 1.0
					if above {
						outX, outY = 0.0, -1.0
					}
					addRimWall(&m, grid[j][i], grid[j][i+1], midX+outX, midY+outY)
				}
			}
			if j+1 < h && grid[j+1][i].inside {
				left := i > 0 && grid[j][i-1].inside && grid[j+1][i-1].inside
				right := i+1 < w && grid[j][i+1].inside && grid[j+1][i+1].inside
				if left != right {
					midX := (grid[j][i].top.x + grid[j+1][i].top.x) / 2
					midY := (grid[j][i].top.y + grid[j+1][i].top.y) / 2
					outX, outY := -1.0, 0.0
					if left {
						outX, outY = 1.0, 0.0
					}
					addRimWall(&m, grid[j][i], grid[j+1][i], midX+outX, midY+outY)
				}
			}
		}
	}

	return m
}

// addRimWall adds a vertical quad between adjacent samples. outX/outY is a
// point on the outward (empty) side of the edge so normals face out of the solid.
func addRimWall(m *mesh, p, q sample, outX, outY float64) {
	ex, ey := q.top.x-p.top.x, q.top.y-p.top.y
	// For the quad p.top→q.top→q.bot→p.bot the face normal is
	// edge×(bot−top) = (−ey, ex) in XY. Point that perpendicular at the
	// empty side; flip the order when it does not.
	midX := (p.top.x + q.top.x) / 2
	midY := (p.top.y + q.top.y) / 2
	ox, oy := outX-midX, outY-midY
	if (-ey)*ox+ex*oy < 0 {
		p, q = q, p
	}
	m.add(p.top, q.top, q.bot)
	m.add(p.top, q.bot, p.bot)
}

func writeBinarySTL(w io.Writer, m mesh) error {
	var header [80]byte
	copy(header[:], "coinmaker5000 binary stl")
	if _, err := w.Write(header[:]); err != nil {
		return err
	}
	count := uint32(len(m.triangles))
	if err := binary.Write(w, binary.LittleEndian, count); err != nil {
		return err
	}

	buf := make([]byte, 50)
	for _, t := range m.triangles {
		nx, ny, nz := normal(t.a, t.b, t.c)
		putF32 := func(off int, v float64) {
			binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(float32(v)))
		}
		putF32(0, nx)
		putF32(4, ny)
		putF32(8, nz)
		putF32(12, t.a.x)
		putF32(16, t.a.y)
		putF32(20, t.a.z)
		putF32(24, t.b.x)
		putF32(28, t.b.y)
		putF32(32, t.b.z)
		putF32(36, t.c.x)
		putF32(40, t.c.y)
		putF32(44, t.c.z)
		// buf[48:50] attribute byte count = 0
		buf[48], buf[49] = 0, 0
		if _, err := w.Write(buf); err != nil {
			return err
		}
	}
	return nil
}

func normal(a, b, c vec3) (float64, float64, float64) {
	abx, aby, abz := b.x-a.x, b.y-a.y, b.z-a.z
	acx, acy, acz := c.x-a.x, c.y-a.y, c.z-a.z
	nx := aby*acz - abz*acy
	ny := abz*acx - abx*acz
	nz := abx*acy - aby*acx
	len := math.Sqrt(nx*nx + ny*ny + nz*nz)
	if len < 1e-18 {
		return 0, 0, 0
	}
	return nx / len, ny / len, nz / len
}
