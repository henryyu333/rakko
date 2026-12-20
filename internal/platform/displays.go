package platform

// The display identity every saved layout is keyed by.

import "github.com/egoist/mygo"

// StableDisplay rewrites mygo's display identity to the one saved layouts
// are keyed by.
func StableDisplay(d mygo.Display) mygo.Display {
	d.ID = StableDisplayID(d.ID)
	return d
}

// StableDisplays lists every display with its persistent identity.
func StableDisplays() []mygo.Display {
	ds := mygo.Screen.Displays()
	for i := range ds {
		ds[i] = StableDisplay(ds[i])
	}
	return ds
}
