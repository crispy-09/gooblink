//go:build goobdev

package media

import (
	"maps"
	"slices"

	ms "goobkit/mediasource"
)

// devIDs: development builds look for the development sources too (GoobBar's GoobTestSource).
func devIDs() []string { return slices.Sorted(maps.Keys(ms.DevSources)) }
