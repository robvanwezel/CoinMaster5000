// SPDX-FileCopyrightText: 2026 Rob van Wezel <https://github.com/robvanwezel>
// SPDX-License-Identifier: MIT

//go:build coinui_dev

// Dev adapter: links GOUI's local automation server (semantic snapshots,
// input dispatch) when built with -tags coinui_dev AND GOUI_DEV_ADDR is set.
// Ordinary builds never include it.
package main

import _ "github.com/golang-gui/goui/gui/dev"
