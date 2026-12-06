// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

package stlview

import "math"

// Default field of view in radians when Camera.Fov is zero.
const defaultFov = 35 * math.Pi / 180

// Camera is an orbit camera around Target, with a Z-up world (coin axes).
// Yaw orbits around Z, Pitch is eye elevation above the target.
type Camera struct {
	Yaw    float64 // radians around the Z axis
	Pitch  float64 // radians above the XY plane, clamped to ±1.45
	Dist   float64 // eye→target distance in millimetres
	Target Vec3    // orbit centre in millimetres

	MinDist float64 // zoom clamp, millimetres
	MaxDist float64 // zoom clamp, millimetres

	Fov float64 // vertical field of view in radians; 0 → 35°
}

// NewCamera returns a camera framed on the mesh: looking straight down at
// the raised face, so the initial view matches the source depth map
// (image right → +X, image up → +Y), with the whole mesh inside the view
// frustum.
func NewCamera(m *Mesh) Camera {
	radius := 1.0
	if m != nil {
		radius = m.radius
	}
	return Camera{
		Yaw:     math.Pi,
		Pitch:   1.45, // ≈ top-down; orbit clamp keeps the near-axis view stable
		Dist:    radius * 2.6,
		Target:  m.orbitCenter(),
		MinDist: radius * 0.4,
		MaxDist: radius * 10,
	}
}

func (m *Mesh) orbitCenter() Vec3 {
	if m == nil {
		return Vec3{}
	}
	return m.center
}

// Orbit rotates the camera by screen-space deltas in millimetre-equivalent
// units (typically DIP / 100). Moving the pointer right spins the scene so
// the surface under the cursor follows the drag (grab-the-coin feel).
func (c *Camera) Orbit(dx, dy float64) {
	c.Yaw += dx
	c.Pitch += dy
	const limit = 1.45
	if c.Pitch > limit {
		c.Pitch = limit
	}
	if c.Pitch < -limit {
		c.Pitch = -limit
	}
}

// Zoom multiplies the eye distance by factor (>1 brings the eye closer),
// clamped to the camera's distance range.
func (c *Camera) Zoom(factor float64) {
	if factor <= 0 {
		return
	}
	d := c.Dist / factor
	if d < c.MinDist {
		d = c.MinDist
	}
	if d > c.MaxDist {
		d = c.MaxDist
	}
	c.Dist = d
}

// Pan slides the orbit target so the scene follows a screen drag of dx/dy
// millimetres (dx positive right, dy positive down, in screen orientation).
func (c *Camera) Pan(dx, dy float64) {
	b := c.basis()
	c.Target = c.Target.sub(b.right.mul(dx)).add(b.up.mul(dy))
}

// fov returns the effective vertical field of view.
func (c *Camera) fov() float64 {
	if c.Fov > 0 && c.Fov < math.Pi {
		return c.Fov
	}
	return defaultFov
}

// viewBasis is the orthonormal camera basis plus eye position.
type viewBasis struct {
	right, up, fwd, eye Vec3
}

func (c *Camera) basis() viewBasis {
	cp, sp := math.Cos(c.Pitch), math.Sin(c.Pitch)
	cy, sy := math.Cos(c.Yaw), math.Sin(c.Yaw)
	dir := Vec3{X: cp * sy, Y: cp * cy, Z: sp}
	eye := c.Target.add(dir.mul(c.Dist))
	fwd := dir.mul(-1)
	// Right-handed view: right = fwd×Z-up, up = right×fwd, so
	// right×up = -fwd and the image is not mirrored. (Pitch is clamped
	// well below ±π/2, so fwd is never parallel to Z.)
	right := norm(cross(fwd, Vec3{Z: 1}))
	up := cross(right, fwd)
	return viewBasis{right: right, up: up, fwd: fwd, eye: eye}
}

// MMPerPixel reports the world millimetres covered by one unit of a view
// that is viewExtent units tall at the target distance (pass pixels or DIPs
// consistently; the UI passes DIP height to convert drags into pans).
func (c *Camera) MMPerPixel(viewExtent float64) float64 {
	if viewExtent <= 0 {
		return 0
	}
	return 2 * c.Dist * math.Tan(c.fov()/2) / viewExtent
}
