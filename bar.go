package main

import "gooblink/internal/control"

// barFeed feeds GoobLink's GoobBar plugin over the control channel.
type barFeed struct {
	svc *Link
	srv *control.Server
}

func newBarFeed(svc *Link) *barFeed { return &barFeed{svc: svc} }

func (b *barFeed) handle(typ string, m control.Msg, sub func([]string)) (control.Msg, error, bool) {
	return nil, nil, false
}
