package services

import (
	"testing"
	"time"
)

func TestPlaybackFeedFoldsAndSendsTheLatest(t *testing.T) {
	f := NewPlaybackFeed()
	ch, stop := f.Subscribe()
	defer stop()
	var hooked []PlaybackEvent
	f.OnPublish(func(e PlaybackEvent) { hooked = append(hooked, e) })

	if !f.Publish(PlaybackEvent{MediaID: 7, Position: 10, Duration: 100}) {
		t.Fatal("first change was folded")
	}
	if f.Publish(PlaybackEvent{MediaID: 7, Position: 12, Duration: 100}) {
		t.Fatal("a change 0 s later went out on its own")
	}
	if !f.Publish(PlaybackEvent{MediaID: 8, Position: 5, Duration: 100}) {
		t.Fatal("another title was folded")
	}
	if !f.Publish(PlaybackEvent{MediaID: 7, Position: 95, Duration: 100, Completed: true}) {
		t.Fatal("finishing a title was folded")
	}
	got := []PlaybackEvent{<-ch, <-ch, <-ch}
	if got[0].MediaID != 7 || got[1].MediaID != 8 || !got[2].Completed || got[0].Type != "progress_changed" {
		t.Fatalf("events %+v", got)
	}
	if len(hooked) != 3 {
		t.Fatalf("hook saw %d events", len(hooked))
	}

	// A folded change goes out when the gap ends.
	f.Publish(PlaybackEvent{MediaID: 9, Position: 1, Duration: 100})
	<-ch
	f.Publish(PlaybackEvent{MediaID: 9, Position: 3, Duration: 100})
	select {
	case e := <-ch:
		if e.MediaID != 9 || e.Position != 3 {
			t.Fatalf("trailing event %+v", e)
		}
	case <-time.After(playbackEventGap + 2*time.Second):
		t.Fatal("the latest place never went out")
	}
}
