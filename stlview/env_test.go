// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package stlview

import (
	"image"
	"math"
	"os"
	"strconv"
	"testing"
)

// encodeRGBE packs a float colour as an RGBE quad using the reference
// scale: value = (byte+0.5)·2^(exp−136).
func encodeRGBE(r, g, b float64) [4]byte {
	m := math.Max(r, math.Max(g, b))
	if m < 1e-30 {
		return [4]byte{}
	}
	_, e := math.Frexp(m)
	exp := e + 128
	scale := math.Ldexp(1, 136-exp)
	q := func(v float64) byte {
		c := int(v*scale + 0.5)
		if c < 0 {
			c = 0
		}
		if c > 255 {
			c = 255
		}
		return byte(c)
	}
	return [4]byte{q(r), q(g), q(b), byte(exp)}
}

// buildRawHDR assembles a minimal Radiance file with raw scanlines.
func buildRawHDR(w, h int, px [][3]float64) []byte {
	var out []byte
	out = append(out, []byte("#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y "+strconv.Itoa(h)+" +X "+strconv.Itoa(w)+"\n")...)
	for _, p := range px {
		quad := encodeRGBE(p[0], p[1], p[2])
		out = append(out, quad[:]...)
	}
	return out
}

func TestParseRadianceRaw(t *testing.T) {
	w, h := 6, 2
	px := make([][3]float64, w*h)
	want := [][3]float64{{0.5, 1, 2}, {10, 0, 0}, {0, 0, 100}, {0, 0, 0}, {1, 1, 1}, {3, 2, 1},
		{0.25, 0.5, 0.75}, {7, 7, 7}, {2, 4, 8}, {1000, 500, 250}, {0.1, 0.2, 0.3}, {5, 0, 5}}
	for i := range px {
		px[i] = want[i]
	}
	gotW, gotH, rgb, err := parseRadiance(buildRawHDR(w, h, px))
	if err != nil {
		t.Fatal(err)
	}
	if gotW != w || gotH != h {
		t.Fatalf("dimensions %d×%d, want %d×%d", gotW, gotH, w, h)
	}
	for i, exp := range want {
		m := math.Max(exp[0], math.Max(exp[1], exp[2]))
		for c, e := range [3]float64(exp) {
			got := float64(rgb[i*3+c])
			// RGBE quantises relative to the pixel's max channel.
			if math.Abs(got-e) > math.Max(m/200, e*0.05) {
				t.Fatalf("px %d ch %d: got %v want %v", i, c, got, e)
			}
		}
	}
}

func TestParseRadianceRLE(t *testing.T) {
	w, h := 10, 1
	col := [3]float64{2, 1, 0.5}
	quad := encodeRGBE(col[0], col[1], col[2])
	var out []byte
	out = append(out, []byte("#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 10\n")...)
	out = append(out, 2, 2, byte(w>>8), byte(w&0xff)) // classic scanline header
	for c := 0; c < 4; c++ {
		out = append(out, byte(128+w), quad[c]) // one run covering the row
	}
	gotW, gotH, rgb, err := parseRadiance(out)
	if err != nil {
		t.Fatal(err)
	}
	if gotW != w || gotH != h {
		t.Fatalf("dimensions %d×%d", gotW, gotH)
	}
	for i := 0; i < w; i++ {
		for c := 0; c < 3; c++ {
			got := float64(rgb[i*3+c])
			if math.Abs(got-col[c]) > col[c]*0.02 {
				t.Fatalf("px %d ch %d: got %v want %v", i, c, got, col[c])
			}
		}
	}
}

func TestParseRadianceRejectsGarbage(t *testing.T) {
	if _, _, _, err := parseRadiance([]byte("not an hdr file at all")); err == nil {
		t.Fatal("expected rejection of non-Radiance bytes")
	}
}

func TestEnvironmentSampleSkyAndGround(t *testing.T) {
	// 16×8 equirect: blue sky above, red ground below.
	w, h := 16, 8
	px := make([][3]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if y < h/2 {
				px[y*w+x] = [3]float64{1, 2, 4}
			} else {
				px[y*w+x] = [3]float64{4, 1, 0}
			}
		}
	}
	env, err := NewEnvironment(buildRawHDR(w, h, px))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b := env.Sample(Vec3{Z: 1}, 0)
	if !(b > r && g > r) {
		t.Fatalf("zenith should hit the blue half, got %v %v %v", r, g, b)
	}
	r, g, b = env.Sample(Vec3{Z: -1}, 0)
	if !(r > b && r > g) {
		t.Fatalf("nadir should hit the red half, got %v %v %v", r, g, b)
	}
	// Rough sampling must not blow up: values stay finite and non-negative.
	for _, d := range []Vec3{{X: 1}, {Y: -1}, {X: 1, Y: 1, Z: 1}} {
		for _, rough := range []float64{0, 0.5, 1} {
			r, g, b := env.Sample(d, rough)
			if !(r >= 0 && g >= 0 && b >= 0) || math.IsNaN(float64(r+g+b)) {
				t.Fatalf("bad sample d=%v rough=%v: %v %v %v", d, rough, r, g, b)
			}
		}
	}
}

func TestBundledEnvironment(t *testing.T) {
	const path = "../assets/environment.hdr"
	if _, err := os.Stat(path); err != nil {
		t.Skip("bundled .hdr not present")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	env, err := NewEnvironment(data)
	if err != nil {
		t.Fatal(err)
	}
	sum := float32(0)
	for _, d := range []Vec3{{X: 1}, {Y: 1}, {Z: 1}, {X: 1, Y: 1, Z: 1}, {X: -1, Z: -1}} {
		r, g, b := env.Sample(d, 0.2)
		if math.IsNaN(float64(r + g + b)) {
			t.Fatalf("NaN sample at %v", d)
		}
		sum += r + g + b
	}
	if sum <= 0 {
		t.Fatal("bundled environment sampled fully black")
	}
}

func TestRenderBrassEnvironment(t *testing.T) {
	mesh, err := ParseSTL(coinSTL(t))
	if err != nil {
		t.Fatal(err)
	}
	env, err := NewEnvironment(buildRawHDR(16, 8, func() [][3]float64 {
		px := make([][3]float64, 16*8)
		for i := range px {
			px[i] = [3]float64{2, 2, 4}
		}
		return px
	}()))
	if err != nil {
		t.Fatal(err)
	}
	cam := NewCamera(mesh)

	shaded := image.NewRGBA(image.Rect(0, 0, 120, 90))
	Render(shaded, mesh, cam, Brass)
	lit := image.NewRGBA(image.Rect(0, 0, 120, 90))
	RenderWithEnvironment(lit, mesh, cam, Brass, env)
	if !differ(shaded, lit) {
		t.Fatal("environment must change the brass look")
	}

	// Clay ignores the environment entirely.
	c0 := image.NewRGBA(image.Rect(0, 0, 120, 90))
	Render(c0, mesh, cam, Clay)
	c1 := image.NewRGBA(image.Rect(0, 0, 120, 90))
	RenderWithEnvironment(c1, mesh, cam, Clay, env)
	if differ(c0, c1) {
		t.Fatal("clay must be identical with and without an environment")
	}
}
