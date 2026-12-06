//go:build goobdev

package main

import ms "goobkit/mediasource"

// linkChecker: a development build that isn't signed checks GoobLink as the same user only.
func linkChecker() ms.Checker {
	if ms.SystemChecker().Ready() == nil {
		return ms.SystemChecker()
	}
	return ms.SameUserOnly()
}
