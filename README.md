<!-- SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel> -->
<!-- SPDX-License-Identifier: MIT -->

![CoinMaster5000 banner](docs/images/banner.png)

<p align="center">
  <a href="https://github.com/robvanwezel/CoinMaster5000/actions/workflows/go.yml"><img src="https://github.com/robvanwezel/CoinMaster5000/actions/workflows/go.yml/badge.svg" alt="Build"></a>
  <img src="https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white" alt="Go 1.25">
  <img src="https://img.shields.io/badge/CGO--free-yes-brightgreen" alt="CGO-free">
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS-lightgrey" alt="Windows, macOS, Linux">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="License: MIT"></a>
  <a href="https://api.reuse.software/info/github.com/robvanwezel/CoinMaster5000"><img src="https://api.reuse.software/badge/github.com/robvanwezel/CoinMaster5000" alt="REUSE Status: Fail (until published)"></a>
</p>

Turn a PNG depth map into a coin-shaped binary STL, ready for CNC engraving or 3D printing.
Black pixels become the base slab, white pixels rise to full relief. 

The release version contains a desktop app (Windows/macOS only) with a live 3D preview via software renderer.

The source code contains both the desktop app and a CLI app that can be built for Linux as well as Windows/macOS.

## The app

![CoinMaster5000 desktop UI](docs/images/app-screenshot.png)

Load a depth map (drag & drop onto the marked zone or click the [Open PNG...] button to browse). Tune diameter, thickness, relief, rim, and other settings), then check the updated STL 3D view to see if that's what how you want it. Click [Save STL...] once you're happy with the result to store the file to disk. Some tips:

#### Built-in help
> To get more information on a setting, hover your mouse over its label to get a tooltip pop-up with more information. 

#### Engraving depth
> The default total height of a coin is set to **2.85mm** (2mm from bottom of coin to base, 0.85 mm from base to top of coin). This intentionally carves away a bit more material than needed from a 3mm thick coin, to reduce the risk of height misalignment issues causing a 'flattened' relief.

#### Other shapes
> With the default corner radius, the input image will always be cropped to an exact circular shape, as that's the main purpose of this app. However, you can also generate other shapes by setting the corner radius to a non-0 value (e.g. 0.01). In that case, the diameter size will be applied to the largest dimension (E.g. a 1000x500 image with size set to 40mm will result in a 40mm x 20mm STL)

#### Nicer reflections
> To improve the "brass" material reflections in the preview screen, find and download an HDRI file (I used [this one](https://polyhaven.com/a/industrial_pipe_and_valve_01) for the screenshots), rename it to "environment.hdr" and place it in the application folder. I did not want to deal with any potential licensing issues here so I did not include it with the project, and the application runs fine without it, but it makes things look just a little bit nicer if you have it.

## Further documentation

- [Input image requirements](docs/input_images.md)
- [Using the generated STL files in Makera Studio](docs/makera_studio.md)
- [Frequently Asked Questions (hypothetically)](docs/faq.md)

## License

This application:
[MIT](LICENSE) 

See [THIRD-PARTY-LICENSES.md](THIRD-PARTY-LICENSES.md) for the licenses of the linked Go modules. 

The repo is [REUSE](https://reuse.software/) compliant.
