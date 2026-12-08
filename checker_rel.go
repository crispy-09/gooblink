//go:build !goobdev

package main

import ms "goobkit/mediasource"

// controlChecker: the system's checks (same user; on macOS the peer signed as a GoobLink identifier by this
// program's team, or with its own certificate when it has no Team ID). An ad hoc macOS build can't make them and
// so takes no commands at all.
func controlChecker() ms.Checker {
	if c := ms.SystemChecker(); c.Ready() == nil {
		return c
	}
	return nil
}
