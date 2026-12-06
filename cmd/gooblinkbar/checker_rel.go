//go:build !goobdev

package main

import ms "goobkit/mediasource"

func linkChecker() ms.Checker {
	if ms.SystemChecker().Ready() == nil {
		return ms.SystemChecker()
	}
	return nil
}
