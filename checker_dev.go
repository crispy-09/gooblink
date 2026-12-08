//go:build goobdev

package main

import ms "goobkit/mediasource"

// controlChecker: a development build checks signatures when it is signed, and otherwise only that the other end
// is the same user (an ad hoc development build has no team or certificate to check against).
func controlChecker() ms.Checker {
	if c := ms.SystemChecker(); c.Ready() == nil {
		return c
	}
	return ms.SameUserOnly()
}
