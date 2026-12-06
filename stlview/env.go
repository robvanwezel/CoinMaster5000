// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package stlview

import (
	"fmt"
	"math"
)

// An Environment is a prefiltered cubemap chain built once from an
// equirectangular Radiance .hdr panorama. The Brass material samples it
// along the mirror direction; roughness selects a mip level. It is
// immutable after construction, so Render can read it freely.
type Environment struct {
	sizes []int       // cube edge length per level, base first (base, /2, … 1)
	mips  [][]float32 // mips[level]: 6 faces × size² RGB float32, face-major
}

// envBaseFace is the edge length of the highest-detail cube face.
const envBaseFace = 256

// NewEnvironment decodes equirectangular Radiance .hdr bytes, converts them
// to a cube map and builds a box-filtered mip chain down to 1×1 faces.
// Call it once per HDRI on a background goroutine; it is too heavy for the
// GUI paint path.
func NewEnvironment(hdr []byte) (*Environment, error) {
	w, h, pix, err := parseRadiance(hdr)
	if err != nil {
		return nil, err
	}
	e := &Environment{}
	s := envBaseFace
	e.sizes = append(e.sizes, s)
	e.mips = append(e.mips, facesFromEquirect(w, h, pix, s))
	for s /= 2; s >= 1; s /= 2 {
		src := e.mips[len(e.mips)-1]
		e.sizes = append(e.sizes, s)
		e.mips = append(e.mips, blurFaces(downscaleFaces(src, s*2, s), s))
	}
	return e, nil
}

// Sample returns the environment colour along direction d for a roughness
// in [0,1]: 0 samples the sharpest level (polished), 1 the blurriest.
func (e *Environment) Sample(d Vec3, rough float64) (r, g, b float32) {
	if e == nil {
		return 0, 0, 0
	}
	f, u, v := faceOf(norm(d))
	top := len(e.sizes) - 1
	lf := rough * rough * float64(top)
	if lf < 0 {
		lf = 0
	}
	if lf > float64(top) {
		lf = float64(top)
	}
	l0 := int(lf)
	r0, g0, b0 := e.sampleFace(f, u, v, l0)
	wt := lf - float64(l0)
	if wt <= 0 || l0 == top {
		return r0, g0, b0
	}
	r1, g1, b1 := e.sampleFace(f, u, v, l0+1)
	return lerp32(r0, r1, float32(wt)), lerp32(g0, g1, float32(wt)), lerp32(b0, b1, float32(wt))
}

func lerp32(a, b, t float32) float32 { return a + (b-a)*t }

// sampleFace bilinearly samples one cube face at one mip level; edge taps
// clamp, so faces meet with a sub-pixel seam at worst.
func (e *Environment) sampleFace(f int, u, v float64, lvl int) (r, g, b float32) {
	s := e.sizes[lvl]
	x := (u+1)*0.5*float64(s) - 0.5
	y := (v+1)*0.5*float64(s) - 0.5
	if x < 0 {
		x = 0
	}
	if x > float64(s-1) {
		x = float64(s - 1)
	}
	if y < 0 {
		y = 0
	}
	if y > float64(s-1) {
		y = float64(s - 1)
	}
	x0 := int(x)
	y0 := int(y)
	fx, fy := float32(x-float64(x0)), float32(y-float64(y0))
	x1 := x0 + 1
	y1 := y0 + 1
	if x1 > s-1 {
		x1 = s - 1
	}
	if y1 > s-1 {
		y1 = s - 1
	}
	p := e.mips[lvl]
	at := func(px, py int) int { return (f*s*s + py*s + px) * 3 }
	i00, i10, i01, i11 := at(x0, y0), at(x1, y0), at(x0, y1), at(x1, y1)
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	return w00*p[i00] + w10*p[i10] + w01*p[i01] + w11*p[i11],
		w00*p[i00+1] + w10*p[i10+1] + w01*p[i01+1] + w11*p[i11+1],
		w00*p[i00+2] + w10*p[i10+2] + w01*p[i01+2] + w11*p[i11+2]
}

// faceOf maps a unit direction to a cube face plus in-face coordinates in
// [-1,1]. The table matches faceDir below.
func faceOf(d Vec3) (int, float64, float64) {
	ax, ay, az := math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z)
	switch {
	case ax >= ay && ax >= az:
		if d.X >= 0 {
			return 0, -d.Y / d.X, -d.Z / d.X
		}
		return 1, d.Y / ax, -d.Z / ax
	case ay >= ax && ay >= az:
		if d.Y >= 0 {
			return 2, d.X / d.Y, d.Z / d.Y
		}
		return 3, d.X / ay, -d.Z / ay
	default:
		if d.Z >= 0 {
			return 4, d.X / d.Z, -d.Y / d.Z
		}
		return 5, -d.X / az, -d.Y / az
	}
}

// faceDir is the world direction of one texel of one cube face, with
// u right and v down across the face (Z-up world, matching the camera).
func faceDir(f int, u, v float64) Vec3 {
	switch f {
	case 0:
		return Vec3{X: 1, Y: -u, Z: -v} // +X
	case 1:
		return Vec3{X: -1, Y: u, Z: -v} // −X
	case 2:
		return Vec3{X: u, Y: 1, Z: v} // +Y
	case 3:
		return Vec3{X: u, Y: -1, Z: v} // −Y
	case 4:
		return Vec3{X: u, Y: -v, Z: 1} // +Z
	default:
		return Vec3{X: -u, Y: -v, Z: -1} // −Z
	}
}

// facesFromEquirect resamples the panorama (sky at the top row) into six
// cube faces of edge s by bilinear equirectangular sampling. The panorama's
// horizontal centre faces +X.
func facesFromEquirect(w, h int, pix []float32, s int) []float32 {
	out := make([]float32, 6*s*s*3)
	for f := 0; f < 6; f++ {
		for y := 0; y < s; y++ {
			v := 2*(float64(y)+0.5)/float64(s) - 1
			for x := 0; x < s; x++ {
				u := 2*(float64(x)+0.5)/float64(s) - 1
				r, g, b := sampleEquirect(w, h, pix, norm(faceDir(f, u, v)))
				o := (f*s*s + y*s + x) * 3
				out[o], out[o+1], out[o+2] = r, g, b
			}
		}
	}
	return out
}

// sampleEquirect bilinearly samples the panorama along a unit direction:
// longitude wraps, latitude clamps. Image row 0 is the zenith (+Z).
func sampleEquirect(w, h int, pix []float32, d Vec3) (r, g, b float32) {
	u := (math.Atan2(d.Y, d.X)/(2*math.Pi) + 0.5) * float64(w)
	v := (0.5 - math.Asin(clampUnit(d.Z))/math.Pi) * float64(h)

	x0 := int(math.Floor(u - 0.5))
	y0 := int(math.Floor(v - 0.5))
	fx, fy := float32(u-0.5-float64(x0)), float32(v-0.5-float64(y0))
	x0 = ((x0 % w) + w) % w // wrap horizontally
	x1 := (x0 + 1) % w
	if y0 < 0 {
		y0 = 0
	}
	if y0 > h-1 {
		y0 = h - 1
	}
	y1 := y0 + 1
	if y1 > h-1 {
		y1 = h - 1
	}
	at := func(px, py int) int { return (py*w + px) * 3 }
	i00, i10, i01, i11 := at(x0, y0), at(x1, y0), at(x0, y1), at(x1, y1)
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	for c := 0; c < 3; c++ {
		val := w00*pix[i00+c] + w10*pix[i10+c] + w01*pix[i01+c] + w11*pix[i11+c]
		switch c {
		case 0:
			r = val
		case 1:
			g = val
		case 2:
			b = val
		}
	}
	return r, g, b
}

func clampUnit(v float64) float64 {
	if v < -1 {
		return -1
	}
	if v > 1 {
		return 1
	}
	return v
}

// downscaleFaces halves every face with a 2×2 box average.
func downscaleFaces(src []float32, s, d int) []float32 {
	out := make([]float32, 6*d*d*3)
	for f := 0; f < 6; f++ {
		for y := 0; y < d; y++ {
			for x := 0; x < d; x++ {
				for c := 0; c < 3; c++ {
					sum := float32(0)
					for dy := 0; dy < 2; dy++ {
						for dx := 0; dx < 2; dx++ {
							sum += src[(f*s*s+(y*2+dy)*s+x*2+dx)*3+c]
						}
					}
					out[(f*d*d+y*d+x)*3+c] = sum / 4
				}
			}
		}
	}
	return out
}

// blurFaces applies one separable [1 2 1] tent pass per axis per face, so
// rough reflections read as blur rather than boxy mip detail.
func blurFaces(src []float32, s int) []float32 {
	if s <= 1 {
		return src
	}
	tmp := make([]float32, len(src))
	blurPass(src, tmp, s, true)
	out := make([]float32, len(src))
	blurPass(tmp, out, s, false)
	return out
}

func blurPass(src, dst []float32, s int, horiz bool) {
	at := func(f, x, y int) int { return (f*s*s + y*s + x) * 3 }
	for f := 0; f < 6; f++ {
		for a := 0; a < s; a++ {
			for b := 0; b < s; b++ {
				x, y := a, b
				if !horiz {
					x, y = b, a
				}
				xm, xp := x-1, x+1
				if xm < 0 {
					xm = 0
				}
				if xp > s-1 {
					xp = s - 1
				}
				i0, i1, i2 := at(f, xm, y), at(f, x, y), at(f, xp, y)
				for c := 0; c < 3; c++ {
					dst[i1+c] = (src[i0+c] + 2*src[i1+c] + src[i2+c]) / 4
				}
			}
		}
	}
}

// parseRadiance decodes Radiance RGBE (.hdr) bytes into a float32 RGB
// image (row-major, no alpha). It accepts the standard run-length encoding
// and raw 4-byte scanlines. The value scale is (channel+0.5)·2^(exp−136),
// with real light intensities: lamps reach the hundreds.
func parseRadiance(data []byte) (w, h int, rgb []float32, err error) {
	if len(data) < 10 || (string(data[:10]) != "#?RADIANCE" && string(data[:9]) != "#?RGBE") {
		return 0, 0, nil, fmt.Errorf("stlview: not a Radiance .hdr file")
	}
	// Header: comment/option lines, terminated by a blank line.
	i := 0
	for {
		j := indexOf(data[i:], '\n')
		if j < 0 {
			return 0, 0, nil, fmt.Errorf("stlview: .hdr header unterminated")
		}
		line := data[i : i+j]
		i += j + 1
		if len(line) == 0 {
			break
		}
	}
	// Dimensions line, e.g. "-Y 1024 +X 2048": height first, width last.
	j := indexOf(data[i:], '\n')
	if j < 0 {
		return 0, 0, nil, fmt.Errorf("stlview: .hdr dimensions missing")
	}
	dimsLine := string(data[i : i+j])
	i += j + 1
	dims := parseNums(dimsLine)
	if len(dims) != 2 {
		return 0, 0, nil, fmt.Errorf("stlview: bad .hdr dimensions %q", dimsLine)
	}
	h, w = dims[0], dims[1]
	if w < 1 || h < 1 || uint64(w)*uint64(h) > 1<<26 {
		return 0, 0, nil, fmt.Errorf("stlview: unreasonable .hdr size %d×%d", w, h)
	}

	rgb = make([]float32, w*h*3)
	rgbe := make([]byte, w*4)
	for y := 0; y < h; y++ {
		// Radiance RLE scanlines start with 2, 2 and the width as a
		// big-endian 16-bit value. Otherwise the row is raw 4-byte RGBE.
		rle := w >= 8 && i+4 <= len(data) &&
			data[i] == 2 && data[i+1] == 2 &&
			int(data[i+2])<<8|int(data[i+3]) == w
		if rle {
			i += 4
			for c := 0; c < 4; c++ {
				n := 0
				for n < w {
					if i >= len(data) {
						return 0, 0, nil, fmt.Errorf("stlview: .hdr truncated")
					}
					k := int(data[i])
					i++
					if k > 128 { // a run of one value
						k -= 128
						v := data[i]
						i++
						for q := 0; q < k; q++ {
							rgbe[(n+q)*4+c] = v
						}
					} else { // literal run
						for q := 0; q < k; q++ {
							rgbe[(n+q)*4+c] = data[i]
							i++
						}
					}
					n += k
				}
			}
		} else {
			if i+4*w > len(data) {
				return 0, 0, nil, fmt.Errorf("stlview: .hdr truncated")
			}
			copy(rgbe, data[i:i+4*w])
			i += 4 * w
		}
		for x := 0; x < w; x++ {
			o := (y*w + x) * 3
			e := rgbe[x*4+3]
			if e == 0 {
				continue
			}
			scale := float32(math.Ldexp(1, int(e)-136))
			rgb[o] = (float32(rgbe[x*4]) + 0.5) * scale
			rgb[o+1] = (float32(rgbe[x*4+1]) + 0.5) * scale
			rgb[o+2] = (float32(rgbe[x*4+2]) + 0.5) * scale
		}
	}
	return w, h, rgb, nil
}

func indexOf(b []byte, sep byte) int {
	for i := range b {
		if b[i] == sep {
			return i
		}
	}
	return -1
}

// parseNums extracts the signed integers from the dimensions line.
func parseNums(s string) []int {
	var out []int
	for i := 0; i < len(s); {
		if (s[i] != '-' && (s[i] < '0' || s[i] > '9')) ||
			(s[i] == '-' && (i+1 >= len(s) || s[i+1] < '0' || s[i+1] > '9')) {
			i++
			continue
		}
		j := i
		if s[j] == '-' {
			j++
		}
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		n := 0
		neg := s[i] == '-'
		for k := i; k < j; k++ {
			if s[k] >= '0' && s[k] <= '9' {
				n = n*10 + int(s[k]-'0')
			}
		}
		if neg {
			n = -n
		}
		out = append(out, n)
		i = j
	}
	return out
}
