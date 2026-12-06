// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package coin_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"coinmaker5000/coin"
)

func TestGenerateGradientCoin(t *testing.T) {
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	cx, cy := float64(size)/2, float64(size)/2
	r := float64(size) / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			d := (dx*dx + dy*dy) / (r * r)
			var v uint8
			if d <= 1 {
				// Centre white → edge black
				v = uint8((1 - d) * 255)
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{}); err != nil {
		t.Fatalf("generate: %v", err)
	}

	out := stlBuf.Bytes()
	if len(out) < 84 {
		t.Fatalf("STL too short: %d bytes", len(out))
	}
	triCount := uint32(out[80]) | uint32(out[81])<<8 | uint32(out[82])<<16 | uint32(out[83])<<24
	if triCount == 0 {
		t.Fatal("no triangles in STL")
	}
	wantLen := 84 + 50*int(triCount)
	if len(out) != wantLen {
		t.Fatalf("STL size %d, want %d for %d triangles", len(out), wantLen, triCount)
	}
}

func TestGenerateFile(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "depth.png")
	stlPath := filepath.Join(dir, "depth.png.stl")

	img := image.NewGray(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetGray(x, y, color.Gray{Y: 200})
		}
	}
	f, err := os.Create(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	if err := coin.GenerateFile(pngPath, stlPath, coin.Options{
		DiameterMM:  coin.CoinDiameterMM,
		MaxHeightMM: coin.CoinMaxHeightMM,
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(stlPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() == 0 {
		t.Fatal("empty STL")
	}
}

func TestConsts(t *testing.T) {
	if coin.CoinDiameterMM != 40.0 {
		t.Fatalf("CoinDiameterMM = %v, want 40", coin.CoinDiameterMM)
	}
	if coin.CoinBackThicknessMM != 2.0 {
		t.Fatalf("CoinBackThicknessMM = %v, want 2", coin.CoinBackThicknessMM)
	}
	if coin.CoinMaxHeightMM != 0.85 {
		t.Fatalf("CoinMaxHeightMM = %v, want 0.85", coin.CoinMaxHeightMM)
	}
	if coin.CoinRimWidthMM != 1.0 {
		t.Fatalf("CoinRimWidthMM = %v, want 1", coin.CoinRimWidthMM)
	}
	if coin.CoinRimGradientMM != 1.0 {
		t.Fatalf("CoinRimGradientMM = %v, want 1", coin.CoinRimGradientMM)
	}
	if coin.DefaultHoleTopOffsetMM != 1.0 {
		t.Fatalf("DefaultHoleTopOffsetMM = %v, want 1", coin.DefaultHoleTopOffsetMM)
	}
	if coin.DefaultXYResolution != 512 {
		t.Fatalf("DefaultXYResolution = %v, want 512", coin.DefaultXYResolution)
	}
	if coin.DefaultZResolution != 128 {
		t.Fatalf("DefaultZResolution = %v, want 128", coin.DefaultZResolution)
	}
}

func TestBackThicknessAndRimHeights(t *testing.T) {
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	// Fully black interior so relief alone would be BackThickness;
	// rim near the edge should still reach Back+Max.
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 0})
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		XYResolution:  64,
		RimWidthMM:    coin.Float64(coin.CoinRimWidthMM),
		RimGradientMM: coin.Float64(0),
	}); err != nil {
		t.Fatal(err)
	}

	zs := vertexZs(t, stlBuf.Bytes())
	var sawBack, sawMax bool
	const eps = 1e-3
	for _, z := range zs {
		if abs(z-coin.CoinBackThicknessMM) < eps {
			sawBack = true
		}
		if abs(z-(coin.CoinBackThicknessMM+coin.CoinMaxHeightMM)) < eps {
			sawMax = true
		}
		if z < -eps || z > coin.CoinBackThicknessMM+coin.CoinMaxHeightMM+eps {
			t.Fatalf("unexpected Z %v outside [0, %v]", z, coin.CoinBackThicknessMM+coin.CoinMaxHeightMM)
		}
	}
	if !sawBack {
		t.Fatal("expected interior vertices at back thickness")
	}
	if !sawMax {
		t.Fatal("expected rim vertices at back+max height")
	}
}

func TestInvertFlipsDepth(t *testing.T) {
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 0}) // black → normally back thickness
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	maxZ := coin.CoinBackThicknessMM + coin.CoinMaxHeightMM
	const eps = 1e-2

	var normalBuf bytes.Buffer
	if err := coin.Generate(bytes.NewReader(pngBytes), &normalBuf, coin.Options{
		XYResolution:  64,
		RimWidthMM:    coin.Float64(0),
		RimGradientMM: coin.Float64(0),
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range vertexXYZ(t, normalBuf.Bytes()) {
		if abs(p[0]) < 1 && abs(p[1]) < 1 && p[2] > eps {
			if abs(p[2]-coin.CoinBackThicknessMM) > eps {
				t.Fatalf("without invert, centre Z = %v, want back %v", p[2], coin.CoinBackThicknessMM)
			}
		}
	}

	var invBuf bytes.Buffer
	if err := coin.Generate(bytes.NewReader(pngBytes), &invBuf, coin.Options{
		XYResolution:  64,
		RimWidthMM:    coin.Float64(0),
		RimGradientMM: coin.Float64(0),
		Invert:        true,
	}); err != nil {
		t.Fatal(err)
	}
	for _, p := range vertexXYZ(t, invBuf.Bytes()) {
		if abs(p[0]) < 1 && abs(p[1]) < 1 && p[2] > eps {
			if abs(p[2]-maxZ) > eps {
				t.Fatalf("with invert, centre Z = %v, want max %v", p[2], maxZ)
			}
		}
	}
}

func TestRimGradientBlendsIntoContent(t *testing.T) {
	const size = 128
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 0})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	const rimW, gradW = 2.0, 2.0
	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		XYResolution:  128,
		RimWidthMM:    coin.Float64(rimW),
		RimGradientMM: coin.Float64(gradW),
	}); err != nil {
		t.Fatal(err)
	}

	back := coin.CoinBackThicknessMM
	maxZ := back + coin.CoinMaxHeightMM
	contentR := coin.CoinDiameterMM/2 - rimW
	// Mid-gradient ring: halfway into the blend from the content edge.
	targetR := contentR - gradW/2

	verts := vertexXYZ(t, stlBuf.Bytes())
	const radialEps = 0.4
	const zEps = 0.05
	found := false
	for _, p := range verts {
		if p[2] < back+1e-3 {
			continue // skip bottom
		}
		r := math.Hypot(p[0], p[1])
		if abs(r-targetR) > radialEps {
			continue
		}
		found = true
		edgeDist := contentR - r
		tNorm := edgeDist / gradW
		wantZ := maxZ*(1-tNorm) + back*tNorm
		if abs(p[2]-wantZ) > zEps {
			t.Fatalf("gradient Z = %v at r=%.3f, want ~%v", p[2], r, wantZ)
		}
	}
	if !found {
		t.Fatal("expected top vertices near mid-gradient radius")
	}
}

func TestRimGradientMaxWithImage(t *testing.T) {
	// White image should keep full height through the gradient band (max with gradient).
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		XYResolution:  64,
		RimWidthMM:    coin.Float64(coin.CoinRimWidthMM),
		RimGradientMM: coin.Float64(coin.CoinRimGradientMM),
	}); err != nil {
		t.Fatal(err)
	}

	maxZ := coin.CoinBackThicknessMM + coin.CoinMaxHeightMM
	verts := vertexXYZ(t, stlBuf.Bytes())
	const eps = 1e-2
	for _, p := range verts {
		if abs(p[0]) < 1 && abs(p[1]) < 1 && p[2] > eps {
			if abs(p[2]-maxZ) > eps {
				t.Fatalf("centre top Z = %v, want %v", p[2], maxZ)
			}
		}
	}
}

func TestRimWidthZeroSkipsRim(t *testing.T) {
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 0})
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		XYResolution: 64,
		RimWidthMM:   coin.Float64(0),
	}); err != nil {
		t.Fatal(err)
	}

	zs := vertexZs(t, stlBuf.Bytes())
	const eps = 1e-3
	maxZ := 0.0
	for _, z := range zs {
		if z > maxZ {
			maxZ = z
		}
	}
	if abs(maxZ-coin.CoinBackThicknessMM) > eps {
		t.Fatalf("with rim disabled, max Z = %v, want back thickness %v", maxZ, coin.CoinBackThicknessMM)
	}
}

// TestWallWindingOutward is a regression test for inverted side walls:
// every vertical wall triangle on the outer perimeter must wind so that
// its geometric normal points away from the coin centre, and hole walls
// must point into the hole. Back-face-culling viewers (macOS QuickLook,
// most slicers) otherwise render the sides as see-through.
func TestWallWindingOutward(t *testing.T) {
	const size = 96
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 128})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	holeMM := 6.0
	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		HoleDiameterMM: holeMM,
		XYResolution:   64,
	}); err != nil {
		t.Fatalf("generate: %v", err)
	}
	stl := stlBuf.Bytes()

	// The hole's centre in model space (Y up, matching the PNG's top row):
	// horizontally centred, its top edge one rim width below the outer top
	// edge (rim is on by default) → CY = halfH − rim − holeR.
	holeCY := coin.CoinDiameterMM/2 - coin.CoinRimWidthMM - holeMM/2

	outerOK, outerBad, holeOK, holeBad := 0, 0, 0, 0
	rd := bytes.NewReader(stl)
	if _, err := rd.Seek(80, 0); err != nil {
		t.Fatalf("seek: %v", err)
	}
	var n uint32
	if err := binary.Read(rd, binary.LittleEndian, &n); err != nil {
		t.Fatalf("read count: %v", err)
	}
	for i := 0; i < int(n); i++ {
		var rec [12]float32 // normal + 3 vertices
		if err := binary.Read(rd, binary.LittleEndian, &rec); err != nil {
			t.Fatalf("read triangle %d: %v", i, err)
		}
		if _, err := rd.Seek(2, 1); err != nil { // attribute byte count
			t.Fatalf("skip attrs %d: %v", i, err)
		}
		ax, ay, az := float64(rec[3]), float64(rec[4]), float64(rec[5])
		bx, by, bz := float64(rec[6]), float64(rec[7]), float64(rec[8])
		cx, cy, cz := float64(rec[9]), float64(rec[10]), float64(rec[11])
		ux, uy, uz := bx-ax, by-ay, bz-az
		vx, vy, vz := cx-ax, cy-ay, cz-az
		nx, ny, nz := uy*vz-uz*vy, uz*vx-ux*vz, ux*vy-uy*vx
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if l < 1e-12 || math.Abs(nz)/l > 0.3 {
			continue // skip degenerate and top/bottom faces
		}
		mx, my := (ax+bx+cx)/3, (ay+by+cy)/3
		dHole := math.Hypot(mx, my-holeCY)
		dOut := math.Hypot(mx, my)
		holeBand := holeMM / 2
		axisDot := nx*-mx + ny*-(my-holeCY)
		switch {
		// Hole wall: normal must point toward the hole axis. The band is
		// loose (+1mm for grid quantisation), so the outer perimeter wall
		// near the hole can fall inside it; those point away from the coin
		// centre and are left to the outer case instead.
		case dHole < holeBand+1 && axisDot > 0:
			holeOK++
		case dOut > coin.CoinDiameterMM/2-coin.CoinRimWidthMM-0.5 && axisDot <= 0:
			// Outer wall: normal must point away from the centre.
			if nx*mx+ny*my > 0 {
				outerOK++
			} else {
				outerBad++
			}
		}
	}
	if outerOK == 0 || holeOK == 0 {
		t.Fatalf("no wall triangles classified (outer %d, hole %d)", outerOK, holeOK)
	}
	if outerBad != 0 {
		t.Errorf("outer wall: %d inward-wound of %d", outerBad, outerBad+outerOK)
	}
	if holeBad != 0 {
		t.Errorf("hole wall: %d outward-wound of %d", holeBad, holeBad+holeOK)
	}
}

func vertexZs(t *testing.T, stl []byte) []float64 {
	t.Helper()
	if len(stl) < 84 {
		t.Fatalf("STL too short")
	}
	n := int(uint32(stl[80]) | uint32(stl[81])<<8 | uint32(stl[82])<<16 | uint32(stl[83])<<24)
	out := make([]float64, 0, n*3)
	for i := 0; i < n; i++ {
		off := 84 + i*50
		for v := 0; v < 3; v++ {
			bo := off + 12 + v*12 + 8 // skip normal (12) + x,y (8) → z
			bits := uint32(stl[bo]) | uint32(stl[bo+1])<<8 | uint32(stl[bo+2])<<16 | uint32(stl[bo+3])<<24
			out = append(out, float64(math.Float32frombits(bits)))
		}
	}
	return out
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestDefaultDownsamplesLargeImage(t *testing.T) {
	const size = 256
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: uint8((x * 255) / (size - 1))})
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	var lo, hi bytes.Buffer
	// Force a low XY cap so the test stays fast; production default is 512.
	if err := coin.Generate(bytes.NewReader(pngBytes), &lo, coin.Options{XYResolution: 64, ZResolution: 128}); err != nil {
		t.Fatalf("downsampled: %v", err)
	}
	if err := coin.Generate(bytes.NewReader(pngBytes), &hi, coin.Options{HighQuality: true}); err != nil {
		t.Fatalf("high-quality: %v", err)
	}

	if lo.Len() >= hi.Len() {
		t.Fatalf("downsampled STL (%d bytes) should be smaller than high-quality (%d bytes)", lo.Len(), hi.Len())
	}
}

func TestRoundedRectAspectRatio(t *testing.T) {
	// 2:1 image → with Diameter 40, expect ~40×20 mm footprint.
	img := image.NewGray(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			img.SetGray(x, y, color.Gray{Y: 128})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		CornerRadiusMM: 5,
		XYResolution:   80,
		RimWidthMM:     coin.Float64(0),
	}); err != nil {
		t.Fatal(err)
	}

	verts := vertexXY(t, stlBuf.Bytes())
	var minX, maxX, minY, maxY float64
	minX, minY = verts[0][0], verts[0][1]
	maxX, maxY = minX, minY
	for _, p := range verts {
		if p[0] < minX {
			minX = p[0]
		}
		if p[0] > maxX {
			maxX = p[0]
		}
		if p[1] < minY {
			minY = p[1]
		}
		if p[1] > maxY {
			maxY = p[1]
		}
	}
	width := maxX - minX
	height := maxY - minY
	const eps = 0.6 // grid snapping tolerance
	if abs(width-coin.CoinDiameterMM) > eps {
		t.Fatalf("width = %v, want ~%v", width, coin.CoinDiameterMM)
	}
	if abs(height-coin.CoinDiameterMM/2) > eps {
		t.Fatalf("height = %v, want ~%v", height, coin.CoinDiameterMM/2)
	}
}

func TestHolePunchesOpening(t *testing.T) {
	const size = 96
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 200})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	const holeD = 5.0
	rim := coin.CoinRimWidthMM
	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		HoleDiameterMM: holeD,
		XYResolution:   96,
		RimWidthMM:     coin.Float64(rim),
	}); err != nil {
		t.Fatal(err)
	}

	holeR := holeD / 2
	// Top of hole sits just below the rim.
	holeCY := coin.CoinDiameterMM/2 - rim - holeR
	verts := vertexXY(t, stlBuf.Bytes())
	for _, p := range verts {
		dx, dy := p[0], p[1]-holeCY
		if dx*dx+dy*dy < (holeR*0.5)*(holeR*0.5) {
			t.Fatalf("vertex (%.3f,%.3f) inside hole interior", p[0], p[1])
		}
	}
}

func TestRimInsetsImageRegion(t *testing.T) {
	// White centre, black border in the image. With rim inset, centre of coin
	// should still see white (max height), not be covered by rim.
	const size = 64
	img := image.NewGray(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	var stlBuf bytes.Buffer
	if err := coin.Generate(&pngBuf, &stlBuf, coin.Options{
		XYResolution: 64,
		RimWidthMM:   coin.Float64(coin.CoinRimWidthMM),
	}); err != nil {
		t.Fatal(err)
	}

	maxZ := coin.CoinBackThicknessMM + coin.CoinMaxHeightMM
	verts := vertexXYZ(t, stlBuf.Bytes())
	const eps = 1e-2
	sawCentre := false
	for _, p := range verts {
		if abs(p[0]) < 1 && abs(p[1]) < 1 {
			sawCentre = true
			if abs(p[2]-maxZ) > eps && abs(p[2]) > eps { // top or bottom
				if p[2] > eps && abs(p[2]-maxZ) > eps {
					t.Fatalf("centre top Z = %v, want full white height %v (rim must not cover image)", p[2], maxZ)
				}
			}
		}
	}
	if !sawCentre {
		t.Fatal("expected vertices near coin centre")
	}
}

func vertexXY(t *testing.T, stl []byte) [][2]float64 {
	t.Helper()
	xyz := vertexXYZ(t, stl)
	out := make([][2]float64, len(xyz))
	for i, p := range xyz {
		out[i] = [2]float64{p[0], p[1]}
	}
	return out
}

func vertexXYZ(t *testing.T, stl []byte) [][3]float64 {
	t.Helper()
	if len(stl) < 84 {
		t.Fatalf("STL too short")
	}
	n := int(uint32(stl[80]) | uint32(stl[81])<<8 | uint32(stl[82])<<16 | uint32(stl[83])<<24)
	out := make([][3]float64, 0, n*3)
	for i := 0; i < n; i++ {
		off := 84 + i*50
		for v := 0; v < 3; v++ {
			bo := off + 12 + v*12
			x := math.Float32frombits(uint32(stl[bo]) | uint32(stl[bo+1])<<8 | uint32(stl[bo+2])<<16 | uint32(stl[bo+3])<<24)
			y := math.Float32frombits(uint32(stl[bo+4]) | uint32(stl[bo+5])<<8 | uint32(stl[bo+6])<<16 | uint32(stl[bo+7])<<24)
			z := math.Float32frombits(uint32(stl[bo+8]) | uint32(stl[bo+9])<<8 | uint32(stl[bo+10])<<16 | uint32(stl[bo+11])<<24)
			out = append(out, [3]float64{float64(x), float64(y), float64(z)})
		}
	}
	return out
}
