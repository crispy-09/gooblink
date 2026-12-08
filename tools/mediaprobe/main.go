// mediaprobe connects to the media sources running on this computer the way GoobLink does, and says what it
// found, without any titles (the library is private): a development check of the consumer with real, signed
// sources. It must itself be signed as the sources are (the Goob team's identity and the App Group, or the same
// certificate of your own), with an identifier the sources
// accept (see docs/feedback.md about GoobLink's id). Build with -tags goobdev to look for the development sources.
//
//	mediaprobe            report what each source plays (yes/no), its queue length and artwork
//	mediaprobe -id X      look for source X only
//	mediaprobe -handover  also ask each source that takes hand-overs for a song that doesn't exist (nothing plays)
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	ms "goobkit/mediasource"

	"gooblink/internal/core"
	"gooblink/internal/media"
)

func main() {
	handover := flag.Bool("handover", false, "")
	extra := flag.String("id", "", "another source id to look for")
	flag.Parse()
	id, _ := ms.OwnIdentity()
	if id == "" {
		fmt.Println("not signed")
		os.Exit(1)
	}
	var ids []string
	if *extra != "" {
		ids = []string{*extra}
	}
	s := media.New(media.Config{IDs: ids, Me: ms.ConsumerInfo{ID: id, Name: "GoobLink"}, Log: func(l string) { fmt.Println("log:", l) }, Every: 500 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Run(ctx)
	time.Sleep(4 * time.Second)
	if p := s.Problem(); p != "" {
		fmt.Println("problem:", p)
	}
	list := s.Sources()
	fmt.Printf("%d source(s)\n", len(list))
	for _, src := range list {
		m, ok := s.State(src.ID)
		fmt.Printf("- %s: playing=%v hasTrack=%v duration>0=%v upcoming=%d playItems=%v\n", src.ID, src.Playing, ok, m.Duration > 0,
			len(s.Upcoming(src.ID)), src.PlayItems)
		if ok && m.ArtID != "" {
			b, err := s.Artwork(src.ID, m.ArtID)
			fmt.Printf("  artwork: %d bytes, err=%v\n", len(b), err)
		}
		if *handover && src.PlayItems {
			err := s.PlayItems(src.ID, []core.QueueItem{{Title: "zz no such song qq 7781", Artist: "zz nobody qq"}}, 0, 0, true)
			fmt.Printf("  hand-over of a song that doesn't exist: err=%v\n", err)
		}
	}
}
