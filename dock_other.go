//go:build !darwin

package main

// setDockIcon: there is no Dock; the taskbar entry belongs to the window.
func setDockIcon(bool) {}
