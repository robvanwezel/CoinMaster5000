// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package stlview

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"

	"coinmaker5000/coin"
)

func encodePNG(w *bytes.Buffer, img image.Image) error {
	return png.Encode(w, img)
}

// coinSTL builds a default coin STL in memory at a small mesh resolution.
func coinSTL(t *testing.T) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(255 * (1 - float64(x)/63))
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	png := &bytes.Buffer{}
	if err := encodePNG(png, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
	stl := &bytes.Buffer{}
	opts := coin.Options{XYResolution: 64, ZResolution: 32}
	if err := coin.Generate(png, stl, opts); err != nil {
		t.Fatalf("coin.Generate: %v", err)
	}
	return stl.Bytes()
}

func TestParseSTLRoundTrip(t *testing.T) {
	data := coinSTL(t)
	mesh, err := ParseSTL(data)
	if err != nil {
		t.Fatalf("ParseSTL: %v", err)
	}
	if mesh.Triangles() == 0 {
		t.Fatal("expected triangles, got none")
	}
	if want := uint32(mesh.Triangles()); uint32(len(data)) != 84+want*50 {
		t.Fatalf("triangle count inconsistent with STL size")
	}
	// Coin defaults: 40 mm diameter, ≤ back+max height.
	if mesh.radius > coin.CoinDiameterMM {
		t.Fatalf("bounding radius %v mm implausible for a %v mm coin", mesh.radius, coin.CoinDiameterMM)
	}
	for _, v := range mesh.verts {
		if math.Abs(v.X) > coin.CoinDiameterMM/2+0.01 || math.Abs(v.Y) > coin.CoinDiameterMM/2+0.01 {
			t.Fatalf("vertex %v outside coin footprint", v)
		}
		if v.Z < -0.01 || v.Z > coin.CoinBackThicknessMM+coin.CoinMaxHeightMM+0.01 {
			t.Fatalf("vertex %v outside coin height range", v)
		}
	}
	// Welding must keep every face index in range.
	for _, f := range mesh.faces {
		for _, i := range [3]int32{f.a, f.b, f.c} {
			if i < 0 || int(i) >= len(mesh.verts) {
				t.Fatalf("face index %d out of range (%d vertices)", i, len(mesh.verts))
			}
		}
	}
}

func TestParseSTLRejectsGarbage(t *testing.T) {
	if _, err := ParseSTL([]byte("solid foo\nfacet normal ...")); err == nil {
		t.Fatal("expected ASCII STL to be rejected")
	}
	if _, err := ParseSTL(make([]byte, 10)); err == nil {
		t.Fatal("expected truncated STL to be rejected")
	}
}

func TestRenderMaterials(t *testing.T) {
	mesh, err := ParseSTL(coinSTL(t))
	if err != nil {
		t.Fatal(err)
	}
	cam := NewCamera(mesh)

	render := func(mat Material) *image.RGBA {
		dst := image.NewRGBA(image.Rect(0, 0, 240, 180))
		Render(dst, mesh, cam, mat)
		return dst
	}

	clay := render(Clay)
	brass := render(Brass)
	wire := render(Wireframe)
	bg := renderNoMesh(t)

	fgPixels := func(img *image.RGBA) int {
		n := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				if diff(img, bg, x, y) > 0.15 {
					n++
				}
			}
		}
		return n
	}
	if n := fgPixels(clay); n < 5000 {
		t.Fatalf("clay render covered too few pixels: %d", n)
	}
	if n := fgPixels(brass); n < 5000 {
		t.Fatalf("brass render covered too few pixels: %d", n)
	}
	if n := fgPixels(wire); n < 2000 {
		t.Fatalf("wireframe render covered too few pixels: %d", n)
	}

	if !differ(clay, brass) {
		t.Fatal("brass should render differently from clay")
	}
}

func TestRenderCameraInteraction(t *testing.T) {
	mesh, err := ParseSTL(coinSTL(t))
	if err != nil {
		t.Fatal(err)
	}
	cam := NewCamera(mesh)
	a := image.NewRGBA(image.Rect(0, 0, 200, 150))
	Render(a, mesh, cam, Clay)

	cam.Orbit(0.8, 0.4)
	b := image.NewRGBA(image.Rect(0, 0, 200, 150))
	Render(b, mesh, cam, Clay)
	if !differ(a, b) {
		t.Fatal("orbiting should change the render")
	}

	cam.Pan(2, 1)
	c := image.NewRGBA(image.Rect(0, 0, 200, 150))
	Render(c, mesh, cam, Clay)
	if !differ(b, c) {
		t.Fatal("panning should change the render")
	}

	before := cam.Dist
	cam.Zoom(2)
	if cam.Dist >= before {
		t.Fatalf("zoom in should reduce distance: %v → %v", before, cam.Dist)
	}
	for i := 0; i < 20; i++ {
		cam.Zoom(1.5)
	}
	if cam.Dist < cam.MinDist-1e-9 {
		t.Fatalf("zoom-in clamp failed: %v < %v", cam.Dist, cam.MinDist)
	}
	for i := 0; i < 20; i++ {
		cam.Zoom(0.5)
	}
	if cam.Dist > cam.MaxDist+1e-9 {
		t.Fatalf("zoom-out clamp failed: %v > %v", cam.Dist, cam.MaxDist)
	}
}

func TestRenderNilMesh(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 40, 30))
	Render(dst, nil, NewCamera(nil), Clay)
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			if c := dst.At(x, y); c.(color.RGBA).A != 255 {
				t.Fatalf("background pixel %d,%d not opaque", x, y)
			}
		}
	}
}

// TestCameraBasisHandedness pins the non-mirrored view orientation: a
// right-handed camera basis (right × up = -fwd) with the view up axis
// biased toward world +Z. The old basis (cross(Z, fwd)) produced a
// horizontally mirrored image.
func TestCameraBasisHandedness(t *testing.T) {
	cam := Camera{Yaw: 0.6, Pitch: 0.9, Dist: 100}
	b := cam.basis()
	for _, tc := range []struct {
		name string
		v    Vec3
	}{{"right", b.right}, {"up", b.up}, {"fwd", b.fwd}} {
		if l := dot(tc.v, tc.v); math.Abs(l-1) > 1e-9 {
			t.Fatalf("%s not unit: |v|² = %v", tc.name, l)
		}
	}
	if math.Abs(dot(b.right, b.up)) > 1e-9 || math.Abs(dot(b.right, b.fwd)) > 1e-9 || math.Abs(dot(b.up, b.fwd)) > 1e-9 {
		t.Fatal("basis not orthogonal")
	}
	if d := dot(cross(b.right, b.up), b.fwd); d > -0.999 {
		t.Fatalf("left-handed basis: right×up·fwd = %v (want -1)", d)
	}
	if b.up.Z <= 0 {
		t.Fatalf("up should lean toward world +Z, got %v", b.up)
	}
}

// TestCameraDefaultTopDown pins the initial view: NewCamera looks down at
// the raised face so the first frame matches the source depth map
// (screen right → +X, screen up → +Y, eye above the coin).
func TestCameraDefaultTopDown(t *testing.T) {
	mesh, err := ParseSTL(coinSTL(t))
	if err != nil {
		t.Fatal(err)
	}
	cam := NewCamera(mesh)
	if cam.Pitch <= 1.3 {
		t.Fatalf("default pitch %v should be near top-down", cam.Pitch)
	}
	b := cam.basis()
	if b.eye.Z <= mesh.center.Z {
		t.Fatalf("eye should sit above the coin: eye %v center %v", b.eye, mesh.center)
	}
	if d := dot(b.right, Vec3{X: 1}); d < 0.99 {
		t.Fatalf("screen right should be +X (depth-map orientation), got dot %v", d)
	}
	if d := dot(b.up, Vec3{Y: 1}); d < 0.99 {
		t.Fatalf("screen up should be +Y (depth-map orientation), got dot %v", d)
	}
}

func TestMMPPerPixel(t *testing.T) {
	cam := Camera{Dist: 100, Fov: defaultFov}
	if mm := cam.MMPerPixel(400); mm <= 0 {
		t.Fatalf("expected positive mm/pixel, got %v", mm)
	}
	if mm := cam.MMPerPixel(0); mm != 0 {
		t.Fatalf("expected 0 for zero height, got %v", mm)
	}
}

// writeSTL encodes plain triangles as a minimal binary STL document.
func writeSTL(t *testing.T, tris [][3]Vec3) []byte {
	t.Helper()
	buf := make([]byte, 84+50*len(tris))
	binary.LittleEndian.PutUint32(buf[80:84], uint32(len(tris)))
	for i, tri := range tris {
		rec := buf[84+i*50:]
		n := cross(tri[1].sub(tri[0]), tri[2].sub(tri[0]))
		for j, v := range [4]Vec3{norm(n), tri[0], tri[1], tri[2]} {
			for k, f := range [3]float64{v.X, v.Y, v.Z} {
				binary.LittleEndian.PutUint32(rec[j*12+k*4:], math.Float32bits(float32(f)))
			}
		}
	}
	return buf
}

// TestRenderSmoothShading checks Gouraud output: a two-triangle tent with
// welded ridge vertices must shade as a gradient (many distinct colours),
// not one flat colour per facet.
func TestRenderSmoothShading(t *testing.T) {
	tris := [][3]Vec3{
		{{0, 0, 2}, {-10, 10, 0}, {-10, 0, 0}},
		{{0, 0, 2}, {10, 0, 0}, {10, 10, 0}},
	}
	mesh, err := ParseSTL(writeSTL(t, tris))
	if err != nil {
		t.Fatal(err)
	}
	if len(mesh.verts) != 5 { // the shared apex must be welded into one vertex
		t.Fatalf("expected 5 welded vertices, got %d", len(mesh.verts))
	}
	cam := NewCamera(mesh)
	dst := image.NewRGBA(image.Rect(0, 0, 200, 150))
	Render(dst, mesh, cam, Clay)

	// Count distinct colours among foreground pixels only.
	bg := image.NewRGBA(image.Rect(0, 0, 200, 150))
	Render(bg, nil, NewCamera(nil), Clay)
	seen := map[color.RGBA]bool{}
	for y := 0; y < 150; y++ {
		for x := 0; x < 200; x++ {
			c := dst.At(x, y).(color.RGBA)
			if diff(dst, bg, x, y) < 0.05 {
				continue
			}
			seen[c] = true
		}
	}
	if len(seen) < 25 { // flat shading would give ~3 (one per facet + rim band)
		t.Fatalf("smooth shading expected a gradient (≥25 colours), got %d", len(seen))
	}
}

// BenchmarkRender measures the UI preview path: a mesh at the preview XY
// cap rendered into a typical viewport framebuffer.
func BenchmarkRender(b *testing.B) {
	img := image.NewGray(image.Rect(0, 0, 512, 512))
	for y := 0; y < 512; y++ {
		for x := 0; x < 512; x++ {
			dx, dy := float64(x-256)/256, float64(y-256)/256
			v := uint8(255 * math.Max(0, 1-dx*dx-dy*dy))
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	pngBuf := &bytes.Buffer{}
	if err := png.Encode(pngBuf, img); err != nil {
		b.Fatal(err)
	}
	stlBuf := &bytes.Buffer{}
	if err := coin.Generate(pngBuf, stlBuf, coin.Options{XYResolution: 200}); err != nil {
		b.Fatal(err)
	}
	mesh, err := ParseSTL(stlBuf.Bytes())
	if err != nil {
		b.Fatal(err)
	}
	cam := NewCamera(mesh)
	dst := image.NewRGBA(image.Rect(0, 0, 800, 600))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Render(dst, mesh, cam, Clay)
	}
}

func renderNoMesh(t *testing.T) *image.RGBA {
	t.Helper()
	dst := image.NewRGBA(image.Rect(0, 0, 240, 180))
	Render(dst, nil, NewCamera(nil), Clay)
	return dst
}

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 65535
}

func diff(a, b *image.RGBA, x, y int) float64 {
	d := luminance(a.At(x, y)) - luminance(b.At(x, y))
	if d < 0 {
		d = -d
	}
	return d
}

func differ(a, b *image.RGBA) bool {
	n := 0
	for y := 0; y < a.Bounds().Dy() && n < 50; y++ {
		for x := 0; x < a.Bounds().Dx(); x++ {
			if diff(a, b, x, y) > 0.1 {
				n++
			}
		}
	}
	return n >= 50
}
