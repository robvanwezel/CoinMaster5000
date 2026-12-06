// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package stlview

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

// Material selects the surface appearance used by Render.
type Material int

const (
	// Clay is a matte, near-white diffuse shader (printer preview).
	Clay Material = iota
	// Brass is a metallic gold shader with strong specular highlights.
	Brass
	// Wireframe draws bright edges over faint shaded faces.
	Wireframe
)

// ParseMaterial maps a material name; unknown names return Clay.
func ParseMaterial(name string) Material {
	switch name {
	case "brass":
		return Brass
	case "wire":
		return Wireframe
	default:
		return Clay
	}
}

// World-space light directions (toward the light), fixed while orbiting.
var (
	light1 = norm(Vec3{X: 0.45, Y: 0.35, Z: 0.85})
	light2 = norm(Vec3{X: -0.55, Y: -0.3, Z: 0.4})
)

// depthBuckets bounds the counting sort used for painter ordering.
const depthBuckets = 1 << 15

// color3 is a working colour with float channels clamped to [0,1].
type color3 struct{ r, g, b float32 }

// vscreen is a vertex after view+projection: screen position, view depth
// and its reciprocal (reused for perspective divides).
type vscreen struct {
	sx, sy float32 // screen pixel coordinates
	vz     float32 // view-space depth (negative when behind the near plane)
	iz     float32 // 1/vz
}

// facevis is a triangle that survived culling, ready for rasterization.
type facevis struct {
	x0, y0, x1, y1, x2, y2 float32
	depth                  float32 // view-space centroid depth, for sorting
	a, b, c                int32   // vertex indices (colour lookup)
}

// scratch bundles the per-frame working buffers; it hangs off the Mesh so
// steady-state rendering allocates nothing.
type scratch struct {
	vp     []vscreen
	col    []color3
	vis    []facevis
	bucket []int32 // bucket id per visible face
	counts []int32 // depthBuckets entries
	starts []int32 // depthBuckets+1 entries
	next   []int32 // scatter cursors (copy of starts)
	order  []int32 // faces sorted far→near by bucket scatter
}

func (s *scratch) reset(nv, nf int) {
	if cap(s.vp) < nv {
		s.vp = make([]vscreen, nv)
	}
	s.vp = s.vp[:nv]
	if cap(s.col) < nv {
		s.col = make([]color3, nv)
	}
	s.col = s.col[:nv]
	if cap(s.vis) < nf {
		s.vis = make([]facevis, 0, nf)
	}
	s.vis = s.vis[:0]
	if s.bucket == nil || len(s.bucket) < nf {
		s.bucket = make([]int32, nf)
	}
	if len(s.counts) < depthBuckets {
		s.counts = make([]int32, depthBuckets)
		s.starts = make([]int32, depthBuckets+1)
		s.next = make([]int32, depthBuckets)
	}
	if cap(s.order) < nf {
		s.order = make([]int32, 0, nf)
	}
	s.order = s.order[:0]
}

// Render draws mesh into dst with the given camera and material.
// dst may be any size ≥ 8×8; a nil or empty mesh only paints the background.
// Render is single-threaded; the UI calls it on the GUI thread.
func Render(dst *image.RGBA, mesh *Mesh, cam Camera, mat Material) {
	RenderWithEnvironment(dst, mesh, cam, mat, nil)
}

// RenderWithEnvironment additionally supplies a prefiltered .hdr panorama
// for the Brass material; a nil env keeps the analytic sky reflection, and
// other materials ignore it.
func RenderWithEnvironment(dst *image.RGBA, mesh *Mesh, cam Camera, mat Material, env *Environment) {
	bounds := dst.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	paintBackground(dst)
	if mesh == nil || len(mesh.faces) == 0 || w < 8 || h < 8 {
		return
	}

	if mesh.scratch == nil {
		mesh.scratch = &scratch{}
	}
	sc := mesh.scratch
	sc.reset(len(mesh.verts), len(mesh.faces))

	b := cam.basis()
	focal := float64(h) / (2 * math.Tan(cam.fov()/2))
	cxf, cyf := float64(w)/2, float64(h)/2
	near := cam.Dist * 0.01
	nearF := float32(near)

	// Project every vertex once per frame.
	vp := sc.vp
	for i := range mesh.verts {
		vx, vy, vz := viewDot(mesh.verts[i].sub(b.eye), b)
		if vz < near {
			vp[i] = vscreen{vz: -1}
			continue
		}
		iz := float32(1 / vz)
		vp[i] = vscreen{
			sx: float32(cxf + focal*vx*float64(iz)),
			sy: float32(cyf - focal*vy*float64(iz)),
			vz: float32(vz),
			iz: iz,
		}
	}

	// Shade every front-of-camera vertex once (Gouraud).
	col := sc.col
	for i := range mesh.verts {
		if vp[i].vz >= nearF {
			col[i] = shadeVertex(mesh.verts[i], mesh.vnorm[i], b.eye, mat, env)
		}
	}

	// Cull and collect visible faces.
	vis := sc.vis
	minD, maxD := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	for _, f := range mesh.faces {
		v0, v1, v2 := &vp[f.a], &vp[f.b], &vp[f.c]
		if v0.vz < nearF || v1.vz < nearF || v2.vz < nearF {
			continue
		}
		area2 := (v1.sx-v0.sx)*(v2.sy-v0.sy) - (v2.sx-v0.sx)*(v1.sy-v0.sy)
		if !(area2 < -1e-4) { // back-facing, degenerate or NaN (front = winding−)
			continue
		}
		minX, maxX := v0.sx, v0.sx
		minY, maxY := v0.sy, v0.sy
		for _, s := range [2]struct{ x, y float32 }{{v1.sx, v1.sy}, {v2.sx, v2.sy}} {
			if s.x < minX {
				minX = s.x
			}
			if s.x > maxX {
				maxX = s.x
			}
			if s.y < minY {
				minY = s.y
			}
			if s.y > maxY {
				maxY = s.y
			}
		}
		if maxX < 0 || maxY < 0 || minX > float32(w) || minY > float32(h) {
			continue
		}
		d := (v0.vz + v1.vz + v2.vz) / 3
		if d < minD {
			minD = d
		}
		if d > maxD {
			maxD = d
		}
		vis = append(vis, facevis{
			x0: v0.sx, y0: v0.sy, x1: v1.sx, y1: v1.sy, x2: v2.sx, y2: v2.sy,
			depth: d,
			a:     f.a, b: f.b, c: f.c,
		})
	}

	// Painter's algorithm via bucket (counting) sort on view depth:
	// O(n) instead of a comparison sort, and coplanar neighbours keep
	// their mesh order inside a bucket.
	if n := len(vis); n > 0 {
		bucket := sc.bucket[:n]
		counts := sc.counts
		for i := range counts {
			counts[i] = 0
		}
		span := maxD - minD
		scale := float32(0)
		if span > 1e-6 {
			scale = float32(depthBuckets-1) / span
		}
		for i := range vis {
			k := int32(0)
			if scale > 0 {
				k = int32((vis[i].depth - minD) * scale)
				if k < 0 {
					k = 0
				} else if k >= depthBuckets {
					k = depthBuckets - 1
				}
			}
			bucket[i] = k
			counts[k]++
		}
		starts := sc.starts
		starts[0] = 0
		for i := 0; i < depthBuckets; i++ {
			starts[i+1] = starts[i] + counts[i]
		}
		copy(sc.next, starts[:depthBuckets]) // scatter cursors
		order := sc.order[:n]
		for i := range vis {
			k := bucket[i]
			order[sc.next[k]] = int32(i)
			sc.next[k]++
		}

		for k := depthBuckets - 1; k >= 0; k-- {
			if counts[k] == 0 {
				continue
			}
			for j := starts[k]; j < starts[k+1]; j++ {
				t := &vis[order[j]]
				fillTriangle(dst, t, col[t.a], col[t.b], col[t.c])
				if mat == Wireframe {
					drawEdges(dst, t)
				}
			}
		}
	}
}

func viewDot(v Vec3, b viewBasis) (float64, float64, float64) {
	return dot(v, b.right), dot(v, b.up), dot(v, b.fwd)
}

// shadeVertex computes the Gouraud surface colour at one vertex using the
// smooth vertex normal. math.Pow is replaced by squaring chains; the
// exponents approximate the original powers.
func shadeVertex(p, n, eye Vec3, mat Material, env *Environment) color3 {
	view := norm(eye.sub(p))
	half := norm(light1.add(view))
	nd1 := n1(dot(n, light1))
	nh := n1(dot(n, half))
	switch mat {
	case Brass:
		if env != nil {
			return shadeBrassEnv(n, view, half, nd1, nh, env)
		}
		spec := pow90(nh) * 1.5
		env := n1(n.Z*0.55 + 0.45)
		env *= env // fake sky/ground reflection
		f := n1(1 - n1(dot(n, view)))
		fres := f * f * f * f * 0.55 // rim glow at grazing angles
		body := 0.20 + 0.45*env + 0.35*nd1
		return clamped(color3{
			r: float32(0.80*body + spec + fres*0.9),
			g: float32(0.62*body + spec + fres*0.75),
			b: float32(0.28*body + spec*0.8 + fres*0.55),
		})
	case Wireframe:
		l := float32(0.16 + 0.10*nd1)
		return color3{r: l * 0.9, g: l * 0.95, b: l * 1.1}
	default: // Clay
		viewHalf := float32(0.08 * pow24(nh))
		l := float32(0.38 + 0.50*nd1 + 0.16*n1(dot(n, light2)))
		return clamped(color3{
			r: float32(0.94)*l + viewHalf,
			g: float32(0.92)*l + viewHalf,
			b: float32(0.89)*l + viewHalf*0.9,
		})
	}
}

// Metal shading constants for environment-lit brass.
const (
	brassF0        = 0.55 // reflectance at normal incidence
	brassRoughness = 0.12 // sharp mirror mip: 0 polished, 1 rough
	brassExposure  = 1.6  // .hdr light units → display range
	brassEnvGain   = 1.6  // sharp reflection brightness after tone mapping
	brassAmbient   = 0.45 // blurred ambient (IBL diffuse) brightness
	brassLightDiff = 0.35 // analytic key-light diffuse weight
	brassLightSpec = 1.1  // analytic key-light specular weight
)

// shadeBrassEnv shades brass as a tinted conductor using image-based
// lighting: a heavily blurred environment along the normal supplies ambient
// (so flat faces aren't black), and a sharper mirror reflection along the
// reflection vector is added with a Schlick Fresnel weight. Both lobes are
// tinted by the brass albedo, which is what reads as "brass". The analytic
// key light is layered on top of both: its diffuse term keeps the relief
// readable in low-contrast areas and its tight specular adds moving
// highlights that make the shape pop while orbiting.
func shadeBrassEnv(n, view, half Vec3, nd1, nh float64, env *Environment) color3 {
	ndv := n1(dot(n, view))
	d := 2 * ndv
	tone := func(v float32) float32 { // Reinhard keeps lamp highlights finite
		x := float64(v) * brassExposure
		return float32(x / (1 + x))
	}
	// Sharp mirror lobe.
	mrx, mrg, mrb := env.Sample(Vec3{X: d*n.X - view.X, Y: d*n.Y - view.Y, Z: d*n.Z - view.Z}, brassRoughness)
	g := float32(brassEnvGain)
	mrx, mrg, mrb = tone(mrx)*g, tone(mrg)*g, tone(mrb)*g
	// Blurred ambient lobe along the surface normal (very rough mip).
	arx, arg, arb := env.Sample(n, 1.0)
	a := float32(brassAmbient)
	arx, arg, arb = tone(arx)*a, tone(arg)*a, tone(arb)*a
	// Schlick Fresnel biases the sharp mirror toward grazing angles.
	f := 1 - ndv
	f2 := f * f
	fres := float32(brassF0 + (1-brassF0)*f2*f2*f)
	// Analytic key light: soft directional diffuse plus a tight specular
	// glint, brass-tinted like the IBL lobes.
	diff := float32(brassLightDiff * nd1)
	spec := float32(brassLightSpec * pow90(nh))
	// Brass albedo tints every lobe (gold: strong red/green, weak blue).
	return clamped(color3{
		r: arx + mrx*fres + diff + spec,
		g: arg*0.86 + mrg*0.72*fres + diff*0.86 + spec*0.86,
		b: arb*0.5 + mrb*0.34*fres + diff*0.5 + spec*0.6,
	})
}

// pow24 = x²⁴ via squaring chain (was math.Pow(x, 24)).
func pow24(x float64) float64 {
	x2 := x * x
	x4 := x2 * x2
	x8 := x4 * x4
	return x8 * x8 * x8
}

// pow90 = x⁹⁰ via squaring chain (was math.Pow(x, 90)).
func pow90(x float64) float64 {
	x2 := x * x
	x4 := x2 * x2
	x8 := x4 * x4
	x16 := x8 * x8
	x32 := x16 * x16
	x64 := x32 * x32
	return x64 * x16 * x8 * x2
}

func n1(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clamped(c color3) color3 {
	cl := func(v float32) float32 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	return color3{r: cl(c.r), g: cl(c.g), b: cl(c.b)}
}

// paintBackground fills dst with a subtle vertical gradient, written two
// little-endian RGBA pixels per store.
func paintBackground(dst *image.RGBA) {
	bounds := dst.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	inv := float64(max(h-1, 1))
	for y := 0; y < h; y++ {
		t := float64(y) / inv
		v0 := 0.10 + 0.07*t
		px := uint32(255)<<24 |
			uint32(int(v0*1.18*255+0.5))<<16 |
			uint32(int(v0*1.0*255+0.5))<<8 |
			uint32(int(v0*0.95*255+0.5))
		px64 := uint64(px) | uint64(px)<<32
		row := dst.Pix[y*dst.Stride:]
		x := 0
		for ; x+1 < w; x += 2 {
			binary.LittleEndian.PutUint64(row[x*4:], px64)
		}
		if x < w {
			binary.LittleEndian.PutUint32(row[x*4:], px)
		}
	}
}

// fillTriangle rasterizes one Gouraud-shaded triangle. The three edge
// half-planes are walked per scanline with precomputed reciprocals (no
// per-row divides), so each pixel inside the span is one incremental
// colour step and one write.
func fillTriangle(dst *image.RGBA, t *facevis, c0, c1, c2 color3) {
	bounds := dst.Bounds()
	w, h := bounds.Dx(), bounds.Dy()

	// Edge A: v0→v1 (barycentric weight of v2), B: v1→v2 (of v0),
	// C: v2→v0 (of v1). w(x+1) = w(x) + q, w(y+1) = w(y) + edge.x.
	ax, ay := t.x1-t.x0, t.y1-t.y0
	bx, by := t.x2-t.x1, t.y2-t.y1
	cx, cy := t.x0-t.x2, t.y0-t.y2
	area2 := (t.x1-t.x0)*(t.y2-t.y0) - (t.x2-t.x0)*(t.y1-t.y0)
	inv := 1 / area2

	// Inside ⇔ area2·w_i ≥ 0 for every edge; q_i is w_i's slope per +x.
	qA, qB, qC := -ay, -by, -cy
	sA, sB, sC := area2*qA, area2*qB, area2*qC
	invqA, invqB, invqC := 1/qA, 1/qB, 1/qC // q==0 handled by the sX==0 branch

	// Colour steps per +1 x: λ0 = wB·inv, λ1 = wC·inv, λ2 = wA·inv.
	dr := (c0.r*-by + c1.r*-cy + c2.r*-ay) * inv
	dg := (c0.g*-by + c1.g*-cy + c2.g*-ay) * inv
	db := (c0.b*-by + c1.b*-cy + c2.b*-ay) * inv

	minY := minF(minF(t.y0, t.y1), t.y2)
	maxY := maxF(maxF(t.y0, t.y1), t.y2)
	yStart := clampI(minY, 0, h-1)
	yEnd := clampI(maxY, 0, h-1)
	xRef := clampF(minF(minF(t.x0, t.x1), t.x2), 0, float32(w-1)) + 0.5

	// Edge function values and zero-crossing x at the first scanline;
	// roots walk incrementally down the triangle.
	fy := float32(yStart) + 0.5
	wA := ax*(fy-t.y0) - ay*(xRef-t.x0)
	wB := bx*(fy-t.y1) - by*(xRef-t.x1)
	wC := cx*(fy-t.y2) - cy*(xRef-t.x2)
	rA := xRef - wA*invqA
	rB := xRef - wB*invqB
	rC := xRef - wC*invqC
	stepA, stepB, stepC := -ax*invqA, -bx*invqB, -cx*invqC

	for y := yStart; y <= yEnd; y++ {
		lo, hi := float32(-1e9), float32(1e9)
		skip := false
		if sA > 0 {
			if rA > lo {
				lo = rA
			}
		} else if sA < 0 {
			if rA < hi {
				hi = rA
			}
		} else if area2*wA < 0 {
			skip = true
		}
		if !skip {
			if sB > 0 {
				if rB > lo {
					lo = rB
				}
			} else if sB < 0 {
				if rB < hi {
					hi = rB
				}
			} else if area2*wB < 0 {
				skip = true
			}
		}
		if !skip {
			if sC > 0 {
				if rC > lo {
					lo = rC
				}
			} else if sC < 0 {
				if rC < hi {
					hi = rC
				}
			} else if area2*wC < 0 {
				skip = true
			}
		}
		if !skip {
			xl := clampI(lo-0.5, 0, w-1)
			xr := clampI(hi-0.5, 0, w-1)
			if xl <= xr {
				// Barycentric weights at the first pixel centre.
				fx := float32(xl) + 0.5
				l0 := (wB + (fx-xRef)*qB) * inv
				l1 := (wC + (fx-xRef)*qC) * inv
				l2 := (wA + (fx-xRef)*qA) * inv
				r, g, bb := c0.r*l0+c1.r*l1+c2.r*l2, c0.g*l0+c1.g*l1+c2.g*l2, c0.b*l0+c1.b*l1+c2.b*l2

				row := dst.Pix[y*dst.Stride:]
				for x := xl; x <= xr; x++ {
					p := row[x*4:]
					p[0] = uint8(int(r*255 + 0.5))
					p[1] = uint8(int(g*255 + 0.5))
					p[2] = uint8(int(bb*255 + 0.5))
					p[3] = 255
					r += dr
					g += dg
					bb += db
				}
			}
		}
		wA += ax
		wB += bx
		wC += cx
		rA += stepA
		rB += stepB
		rC += stepC
	}
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampI(v float32, lo, hi int) int {
	i := int(v)
	if i < lo {
		return lo
	}
	if i > hi {
		return hi
	}
	return i
}

// drawEdges strokes the three facet edges for wireframe mode.
func drawEdges(dst *image.RGBA, t *facevis) {
	c := color.RGBA{R: 215, G: 222, B: 235, A: 255}
	line(dst, t.x0, t.y0, t.x1, t.y1, c)
	line(dst, t.x1, t.y1, t.x2, t.y2, c)
	line(dst, t.x2, t.y2, t.x0, t.y0, c)
}

// line rasterizes a 1px segment with DDA, doubling pixels on diagonal steps
// so slanted lines stay continuous.
func line(dst *image.RGBA, x0, y0, x1, y1 float32, c color.RGBA) {
	ix0, iy0, ix1, iy1 := int(x0+0.5), int(y0+0.5), int(x1+0.5), int(y1+0.5)
	dx, dy := ix1-ix0, iy1-iy0
	steps := abs(dx)
	if abs(dy) > steps {
		steps = abs(dy)
	}
	if steps == 0 {
		plot(dst, ix0, iy0, c)
		return
	}
	xs, ys := float64(dx)/float64(steps), float64(dy)/float64(steps)
	x, y := float64(ix0), float64(iy0)
	for i := 0; i <= steps; i++ {
		px, py := int(x+0.5), int(y+0.5)
		plot(dst, px, py, c)
		x += xs
		y += ys
		if int(x+0.5) != px && int(y+0.5) != py {
			plot(dst, px, int(y+0.5), c)
		}
	}
}

func plot(dst *image.RGBA, x, y int, c color.RGBA) {
	b := dst.Bounds()
	if x < 0 || y < 0 || x >= b.Dx() || y >= b.Dy() {
		return
	}
	p := dst.Pix[y*dst.Stride+x*4:]
	p[0], p[1], p[2], p[3] = c.R, c.G, c.B, 255
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
