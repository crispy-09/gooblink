//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

static void goobSetDock(int show) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSApplicationActivationPolicy want = show ? NSApplicationActivationPolicyRegular : NSApplicationActivationPolicyAccessory;
		if ([NSApp activationPolicy] != want) [NSApp setActivationPolicy:want];
	});
}
*/
import "C"

// setDockIcon shows or removes the app's Dock icon (and its place in the app switcher). Without it the app lives
// in the menu bar only.
func setDockIcon(show bool) {
	if show {
		C.goobSetDock(1)
	} else {
		C.goobSetDock(0)
	}
}
