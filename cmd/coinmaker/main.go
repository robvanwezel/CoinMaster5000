// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

// Command coinmaker converts a PNG depth map into a coin-shaped STL file.
//
// Usage:
//
//	coinmaker [flags] <input.png>
//
// Writes <input.png>.stl next to the input (same path with ".stl" appended).
//
// By default the mesh is limited to 512 samples across the largest dimension and
// 128 height steps, with package-default back thickness and raised rim.
// Pass --high-quality for one sample per source pixel and full Z precision.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"coinmaker5000/coin"
)

func main() {
	opts := coin.Options{}
	var in string

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--high-quality" || arg == "-hq":
			opts.HighQuality = true
		case arg == "--invert":
			opts.Invert = true
		case arg == "--back-thickness":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.BackThicknessMM = v
		case strings.HasPrefix(arg, "--back-thickness="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--back-thickness="))
			if err != nil {
				fatalUsage(err)
			}
			opts.BackThicknessMM = v
		case arg == "--rim-width":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.RimWidthMM = coin.Float64(v)
		case strings.HasPrefix(arg, "--rim-width="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--rim-width="))
			if err != nil {
				fatalUsage(err)
			}
			opts.RimWidthMM = coin.Float64(v)
		case arg == "--rim-gradient":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.RimGradientMM = coin.Float64(v)
		case strings.HasPrefix(arg, "--rim-gradient="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--rim-gradient="))
			if err != nil {
				fatalUsage(err)
			}
			opts.RimGradientMM = coin.Float64(v)
		case arg == "--corner-radius":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.CornerRadiusMM = v
		case strings.HasPrefix(arg, "--corner-radius="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--corner-radius="))
			if err != nil {
				fatalUsage(err)
			}
			opts.CornerRadiusMM = v
		case arg == "--hole-size":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.HoleDiameterMM = v
		case strings.HasPrefix(arg, "--hole-size="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--hole-size="))
			if err != nil {
				fatalUsage(err)
			}
			opts.HoleDiameterMM = v
		case arg == "--diameter":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.DiameterMM = v
		case strings.HasPrefix(arg, "--diameter="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--diameter="))
			if err != nil {
				fatalUsage(err)
			}
			opts.DiameterMM = v
		case arg == "--max-height":
			v, err := needFloat(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.MaxHeightMM = v
		case strings.HasPrefix(arg, "--max-height="):
			v, err := parseFloat(arg, strings.TrimPrefix(arg, "--max-height="))
			if err != nil {
				fatalUsage(err)
			}
			opts.MaxHeightMM = v
		case arg == "--xy-resolution":
			v, err := needInt(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.XYResolution = v
		case strings.HasPrefix(arg, "--xy-resolution="):
			v, err := parseInt(arg, strings.TrimPrefix(arg, "--xy-resolution="))
			if err != nil {
				fatalUsage(err)
			}
			opts.XYResolution = v
		case arg == "--z-resolution":
			v, err := needInt(arg, args, &i)
			if err != nil {
				fatalUsage(err)
			}
			opts.ZResolution = v
		case strings.HasPrefix(arg, "--z-resolution="):
			v, err := parseInt(arg, strings.TrimPrefix(arg, "--z-resolution="))
			if err != nil {
				fatalUsage(err)
			}
			opts.ZResolution = v
		case arg == "-h" || arg == "--help":
			usage(os.Stdout)
			os.Exit(0)
		case strings.HasPrefix(arg, "-"):
			fatalUsage(fmt.Errorf("unknown flag %q", arg))
		default:
			if in != "" {
				fatalUsage(fmt.Errorf("unexpected argument %q", arg))
			}
			in = arg
		}
	}

	if in == "" {
		usage(os.Stderr)
		os.Exit(2)
	}

	out := stlPath(in)
	if err := coin.GenerateFile(in, out, opts); err != nil {
		fmt.Fprintf(os.Stderr, "coinmaker: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(out)
}

func needFloat(flag string, args []string, i *int) (float64, error) {
	if *i+1 >= len(args) {
		return 0, fmt.Errorf("flag %s requires a value", flag)
	}
	*i++
	return parseFloat(flag, args[*i])
}

func parseFloat(flag, s string) (float64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid value for %s: %q", flag, s)
	}
	return v, nil
}

func needInt(flag string, args []string, i *int) (int, error) {
	if *i+1 >= len(args) {
		return 0, fmt.Errorf("flag %s requires a value", flag)
	}
	*i++
	return parseInt(flag, args[*i])
}

func parseInt(flag, s string) (int, error) {
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid value for %s: %q", flag, s)
	}
	return v, nil
}

func fatalUsage(err error) {
	fmt.Fprintf(os.Stderr, "coinmaker: %v\n", err)
	usage(os.Stderr)
	os.Exit(2)
}

func usage(w *os.File) {
	fmt.Fprintf(w, `usage: %s [flags] <input.png>

Flags:
  --high-quality, -hq          one sample per source pixel (large files)
  --invert                     flip depth map (white↔black) before meshing
  --diameter <mm>              largest XY size (default %.3g)
  --back-thickness <mm>        base thickness (default %.3g)
  --max-height <mm>            relief above back for full white (default %.3g)
  --rim-width <mm>             raised outer rim width (default %.3g; 0 disables)
  --rim-gradient <mm>          blend from rim into content (default %.3g; 0 disables)
  --corner-radius <mm>         rounded-rect corner radius (default 0 = circle)
  --hole-size <mm>             hole diameter near top (default 0 = none)
  --xy-resolution <n>          max samples on largest XY dim (default %d)
  --z-resolution <n>           height quantization steps (default %d)

`, os.Args[0], coin.CoinDiameterMM, coin.CoinBackThicknessMM, coin.CoinMaxHeightMM, coin.CoinRimWidthMM,
		coin.CoinRimGradientMM, coin.DefaultXYResolution, coin.DefaultZResolution)
}

func stlPath(pngPath string) string {
	// Always append ".stl" so depth.png → depth.png.stl as requested
	// ("same filename + .stl"), including when the name already has a suffix.
	if strings.HasSuffix(strings.ToLower(pngPath), ".stl") {
		return pngPath
	}
	return pngPath + ".stl"
}
