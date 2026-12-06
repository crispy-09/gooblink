package core

import (
	"testing"

	"gooblink/internal/proto"
)

func TestQueueItemsSplitTheLineUnderTheTitle(t *testing.T) {
	q := queueItems([]proto.Msg{{"t": "Song", "a": "An Album • An Artist"}, {"t": "Other", "a": "Plain Artist", "al": "Given"}})
	if len(q) != 2 || q[0].Artist != "An Artist" || q[0].Album != "An Album" || q[1].Artist != "Plain Artist" || q[1].Album != "Given" {
		t.Fatalf("%+v", q)
	}
}
