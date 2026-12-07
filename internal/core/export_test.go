package core

// WakeGrace lets tests shorten the grace after waking.
var WakeGrace = &wakeGrace

// CarryOnWindow and CarryOnShown let tests shorten the offer after waking.
var CarryOnWindow, CarryOnShown = &carryOnWindow, &carryOnShown
