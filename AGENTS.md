<!-- SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel> -->
<!-- SPDX-License-Identifier: MIT -->

# AGENTS.md — CoinMaker5000

Guidance for AI agents working in this repo.

## What this project is

Go tool that turns a **PNG depth map** into a **coin-shaped binary STL**.

- Module: `coinmaker5000`
- Library: `coin/` — PNG → mesh → STL
- CLI: `cmd/coinmaker/` — `coinmaker [flags] <input.png>` → `<input.png>.stl`
- Desktop UI: `cmd/coinui/` — interactive GOUI app (settings + live 3D STL preview)

Depth is luminance: **black** → base thickness only; **white** → base + max relief. Flat bottom at z=0, raised rim optional, binary STL output.

## Layout

| Path | Role |
|------|------|
| `coin/coin.go` | Mesh generation, constants, `Options`, binary STL writer |
| `coin/coin_test.go` | Library tests (heights, rim, hole, rounded rect, downsampling) |
| `cmd/coinmaker/main.go` | Thin CLI over `coin.GenerateFile` |
| `stlview/` | Pure-Go binary-STL parser + software 3D renderer (orbit camera; clay/brass/wireframe materials) |
| `cmd/coinui/` | GOUI desktop UI: left panel (image + settings), right panel (interactive 3D preview) |
| `go.mod` | Module root (`coinmaker5000`) |

Keep `coin/` and `stlview/` stdlib-only (no third-party deps, no CGO). The one
exception is `cmd/coinui/`, which depends on `github.com/golang-gui/goui` for the
native window — it is a pure-Go toolkit that builds with `CGO_ENABLED=0` on
Windows/macOS/Linux. Do not pull CGO-requiring GUI libs (Fyne, go-gl, etc.) into
any package, and do not add rendering deps to `stlview`.

## Physical model (keep consts authoritative)

Defaults live as named consts in `coin/coin.go`. Change sizes there (or via `Options` / CLI flags), not by scattering magic numbers.

| Const | Meaning |
|-------|---------|
| `CoinDiameterMM` | Largest XY size (circle diameter, or longer side of rounded rect) |
| `CoinBackThicknessMM` | Base slab; black pixels sit at this Z |
| `CoinMaxHeightMM` | Extra relief for full white → total top = back + max |
| `CoinRimWidthMM` | Raised band inward from the edge at full height; `0` skips rim |
| `CoinRimGradientMM` | Blend width just inside the rim (full → back); `0` disables; Z = max(image, gradient) |
| `DefaultHoleTopOffsetMM` | Top gap above hole when rim is off (rim on → offset = rim width) |
| `DefaultXYResolution` | Max samples along the **largest** XY dimension when not high-quality |
| `DefaultZResolution` | Discrete height steps for relief when not high-quality |

Shape modes (`Options.CornerRadiusMM`):

- **0 (default)** → circular coin; shorter image side maps onto the diameter (circular crop)
- **>0** → rounded rectangle preserving image aspect; `DiameterMM` is the longer side; corner radius is the inner fillet (clamped to half-sides)

Hole (`Options.HoleDiameterMM`):

- **0 (default)** → no hole
- **>0** → circular hole of that diameter (mm), centred horizontally; top of hole sits one offset below the outer top edge (rim width if rim on, else `DefaultHoleTopOffsetMM`)

Rim + image:

- Image depth maps into the **content region inside the rim** so the flat rim does not cover image data
- Rim band (outer shape minus content) is always full height when enabled
- Rim gradient band (just inside the rim, width `RimGradientMM`) falls from full height to back thickness; Z = max(image, gradient)
- Rim follows the outer silhouette (circle or rounded rect)

Height rules agents must preserve:

- black → `BackThicknessMM` (or full height when `Options.Invert`)
- white → `BackThicknessMM + MaxHeightMM` (or back thickness when `Options.Invert`)
- rim band (if enabled) → always full height
- rim gradient (if enabled with rim) → lerp full→back over `RimGradientMM`, then max with image
- `Options.RimWidthMM`: `nil` → package default; `*0` → no rim; `*>0` → that width (use `coin.Float64`)
- `Options.RimGradientMM`: `nil` → package default; `*0` → no gradient; `*>0` → that width
- `Options.Invert`: flip depth (white↔black) before meshing; CLI `--invert`
- `CornerRadiusMM` / `HoleDiameterMM`: `0` disables (not “use a non-zero default”)

## Quality / file size

Default path must stay **print-friendly and smaller**:

- Resample so the largest dimension is at most `DefaultXYResolution` (512); scale the other axis for square pixels
- Quantize Z relief to `DefaultZResolution` (128) steps
- Write **binary STL** (not ASCII — ASCII balloons file size ~5×)

`--high-quality` / `Options.HighQuality`: one sample per source pixel, full Z precision. Expect very large files; do not make this the default.

Prefer tuning XY/Z defaults or format over inventing a second mesh pipeline unless asked.

## CLI conventions

```bash
go run ./cmd/coinmaker depth.png
go run ./cmd/coinmaker --invert depth.png
go run ./cmd/coinmaker --high-quality depth.png
go run ./cmd/coinmaker --diameter 40 --max-height 0.85 --xy-resolution 512 --z-resolution 128 depth.png
go run ./cmd/coinmaker --back-thickness 2 --rim-width 1 --rim-gradient 1 depth.png
go run ./cmd/coinmaker --rim-width 0 depth.png
go run ./cmd/coinmaker --corner-radius 5 --hole-size 5 depth.png
```

- Output path is always `input + ".stl"` (e.g. `depth.png` → `depth.png.stl`)
- Keep the CLI thin: parse flags into `coin.Options`, call `GenerateFile`
- New tunable dimensions belong in `coin` consts + `Options` first; expose CLI flags when users need them
- Mirror flag help text from package consts (do not hardcode numbers in usage strings)

Desktop UI (CGO-free, Windows/macOS/Linux):

```bash
CGO_ENABLED=0 go run ./cmd/coinui
```

- The UI mirrors every `coin.Options` field; form defaults are seeded from the
  `coin` consts (never hardcode separate numbers), same rule as CLI help text
- The saved STL always uses the user's exact settings; the 3D preview may
  regenerate a lighter mesh (`previewXYCap` in `cmd/coinui/model.go`) purely
  for interactive software rendering
- File open/save use GOUI's OS-native dialogs; PNGs also drop from Finder/Explorer

## Coding rules for agents

1. **Preserve solid mesh semantics** — closed surfaces, bottom at z=0, outward normals (including hole walls).
2. **Keep dimensions configurable** — package consts + `Options` overrides; zero/negative numeric size fields mean “use default” unless documented otherwise (`RimWidthMM` pointer, and `CornerRadiusMM`/`HoleDiameterMM` where 0 means off).
3. **Do not reintroduce ASCII STL** or full-res-by-default meshes.
4. **Accept any `image/png`-decodable PNG** (8-bit colour/gray through 16-bit gray); depth via luminance.
5. **Map the image inside the rim** for both circle and rounded-rect modes.
6. **Update tests** when consts or height/rim/hole/shape/downsample behaviour change (`coin/coin_test.go`).
7. **Match existing style** — stdlib only where possible, small focused functions, clear const comments.
8. Prefer extending `coin.Generate` / `buildCoinMesh` over duplicating mesh logic in the CLI.

## Verify before finishing

```bash
go test ./...
go run ./cmd/coinmaker <sample.png>   # optional smoke check; confirm .stl size stays reasonable in default mode
CGO_ENABLED=0 go build ./...          # must stay CGO-free, including cmd/coinui
```

When changing mesh logic, sanity-check that default output stays far smaller than `--high-quality` on a large PNG.

## Out of scope unless asked

- Non-PNG inputs, multi-material / colour STLs
- New GUI toolkits or web-based UIs — the desktop UI stays GOUI + `stlview`, CGO-free
- Changing diameter/height defaults “for convenience” without being asked
- Force-push, unrelated refactors, or new markdown docs beyond what was requested
