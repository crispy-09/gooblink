//go:build !goobdev

package main

import "gooblink/internal/core"

// simulate: only development builds (-tags goobdev) can run against the simulated phone.
func simulate(*core.Config) bool { return false }

// devView: development builds can open at a pane or with the panel shown, for screenshots.
func devView() (pane string, panel bool) { return "", false }

// devSize: development builds can open the window at a given size, for screenshots.
func devSize() (w, h int) { return 0, 0 }

// instanceID is the single-instance key: the app's id (the simulator, in development builds, has its own).
func instanceID() string { return appID }
