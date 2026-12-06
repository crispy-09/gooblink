//go:build !goobdev

package main

import "gooblink/internal/core"

// simulate: only development builds (-tags goobdev) can run against the simulated phone.
func simulate(*core.Config) bool { return false }

// devView: development builds can open at a pane or with the panel shown, for screenshots.
func devView() (pane string, panel bool) { return "", false }
