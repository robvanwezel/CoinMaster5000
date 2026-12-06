// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

// Package stlview renders binary STL meshes with a pure-Go software
// rasterizer: perspective projection, an orbit camera, painter's-algorithm
// hidden-surface removal, Gouraud (per-vertex smooth) shading, and three
// materials (clay, brass — optionally lit by an .hdr environment map —
// and wireframe). It has no rendering dependencies and works with
// CGO_ENABLED=0.
package stlview

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Vec3 is a point or vector in model space (millimetres).
type Vec3 struct{ X, Y, Z float64 }

func (v Vec3) sub(o Vec3) Vec3 { return Vec3{v.X - o.X, v.Y - o.Y, v.Z - o.Z} }
func (v Vec3) add(o Vec3) Vec3 { return Vec3{v.X + o.X, v.Y + o.Y, v.Z + o.Z} }
func (v Vec3) mul(s float64) Vec3 {
	return Vec3{v.X * s, v.Y * s, v.Z * s}
}
func dot(a, b Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func cross(a, b Vec3) Vec3 {
	return Vec3{a.Y*b.Z - a.Z*b.Y, a.Z*b.X - a.X*b.Z, a.X*b.Y - a.Y*b.X}
}
func norm(v Vec3) Vec3 {
	l := math.Sqrt(dot(v, v))
	if l < 1e-12 {
		return Vec3{}
	}
	return v.mul(1 / l)
}

// face is one triangle as indices into Mesh.verts, wound counter-clockwise
// around the outward direction (the STL convention).
type face struct{ a, b, c int32 }

// Mesh is a triangle mesh in model space (millimetres). Vertices are welded
// by position, so each vertex can carry one smooth (Gouraud) normal.
type Mesh struct {
	verts []Vec3
	vnorm []Vec3 // unit smooth vertex normals (area-weighted face average)
	faces []face

	center Vec3 // bounding-box centre, used as the default orbit target
	radius float64

	// scratch holds the renderer's per-frame buffers, reused across
	// Render calls on the same mesh.
	scratch *scratch
}

// weldKey quantises a position (1e-5 mm) for vertex welding.
type weldKey struct{ x, y, z int64 }

func weldOf(p Vec3) weldKey {
	const q = 1e5
	return weldKey{
		x: int64(math.Round(p.X * q)),
		y: int64(math.Round(p.Y * q)),
		z: int64(math.Round(p.Z * q)),
	}
}

// ParseSTL decodes a binary STL document (as written by the coin package).
// ASCII STL is rejected with a clear error. Coincident vertices are welded
// and smooth vertex normals are accumulated from the face geometries.
func ParseSTL(data []byte) (*Mesh, error) {
	if len(data) < 84 {
		return nil, fmt.Errorf("stlview: STL too short (%d bytes)", len(data))
	}
	count := binary.LittleEndian.Uint32(data[80:84])
	if uint64(len(data)) != 84+uint64(count)*50 {
		return nil, fmt.Errorf("stlview: not a binary STL (header claims %d triangles, %d bytes present)", count, len(data))
	}
	m := &Mesh{
		verts: make([]Vec3, 0, count),
		vnorm: make([]Vec3, 0, count),
		faces: make([]face, 0, count),
	}
	welded := make(map[weldKey]int32, count)
	for i := 0; i < int(count); i++ {
		rec := data[84+i*50 : 84+i*50+50]
		a, b, c := readVec3(rec[12:24]), readVec3(rec[24:36]), readVec3(rec[36:48])

		var idx [3]int32
		for j, p := range [3]Vec3{a, b, c} {
			k := weldOf(p)
			vi, ok := welded[k]
			if !ok {
				vi = int32(len(m.verts))
				welded[k] = vi
				m.verts = append(m.verts, p)
				m.vnorm = append(m.vnorm, Vec3{})
			}
			idx[j] = vi
		}
		m.faces = append(m.faces, face{a: idx[0], b: idx[1], c: idx[2]})

		// Area-weighted (unnormalised) geometric normal, added to each
		// corner vertex so the final vertex normal averages face
		// orientations proportionally to their area.
		fn := cross(b.sub(a), c.sub(a))
		for _, vi := range idx {
			m.vnorm[vi] = m.vnorm[vi].add(fn)
		}
	}
	for i := range m.vnorm {
		m.vnorm[i] = norm(m.vnorm[i])
	}
	m.recomputeBounds()
	return m, nil
}

func readVec3(b []byte) Vec3 {
	return Vec3{
		X: float64(math.Float32frombits(binary.LittleEndian.Uint32(b[0:4]))),
		Y: float64(math.Float32frombits(binary.LittleEndian.Uint32(b[4:8]))),
		Z: float64(math.Float32frombits(binary.LittleEndian.Uint32(b[8:12]))),
	}
}

func (m *Mesh) recomputeBounds() {
	if len(m.verts) == 0 {
		m.center, m.radius = Vec3{}, 1
		return
	}
	min, max := m.verts[0], m.verts[0]
	for _, p := range m.verts[1:] {
		min.X = math.Min(min.X, p.X)
		min.Y = math.Min(min.Y, p.Y)
		min.Z = math.Min(min.Z, p.Z)
		max.X = math.Max(max.X, p.X)
		max.Y = math.Max(max.Y, p.Y)
		max.Z = math.Max(max.Z, p.Z)
	}
	m.center = Vec3{
		X: (min.X + max.X) / 2,
		Y: (min.Y + max.Y) / 2,
		Z: (min.Z + max.Z) / 2,
	}
	m.radius = math.Max(1, 0.5*math.Sqrt(
		(max.X-min.X)*(max.X-min.X)+
			(max.Y-min.Y)*(max.Y-min.Y)+
			(max.Z-min.Z)*(max.Z-min.Z)))
}

// Triangles returns the facet count.
func (m *Mesh) Triangles() int {
	if m == nil {
		return 0
	}
	return len(m.faces)
}

// TriangleCount reports the facet count of a binary STL document without
// decoding the mesh; 0 means the bytes are not a valid binary STL.
func TriangleCount(data []byte) int {
	if len(data) < 84 {
		return 0
	}
	count := binary.LittleEndian.Uint32(data[80:84])
	if uint64(len(data)) != 84+uint64(count)*50 {
		return 0
	}
	return int(count)
}
