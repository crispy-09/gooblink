//go:build goobdev

package main

import ms "goobkit/mediasource"

// controlChecker: a development build checks signatures when it is signed, and otherwise only that the other end
// is the same user (an unsigned development build has no Team ID to check against).
func controlChecker() ms.Checker {
	if c := ms.SystemChecker(); c.Ready() == nil {
		return c
	}
	return ms.SameUserOnly()
}
