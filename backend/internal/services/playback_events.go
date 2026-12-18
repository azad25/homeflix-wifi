package services

import (
	"sync"
	"time"
)

// PlaybackEvent says that a title's place changed on some device, so every
// other screen can refresh its Continue Watching row at once.
type PlaybackEvent struct {
	Type      string    `json:"type"` // always "progress_changed"
	MediaID   uint      `json:"media_id"`
	Position  float64   `json:"position"`
	Duration  float64   `json:"duration"`
	Completed bool      `json:"completed"`
	At        time.Time `json:"at"`
}

// PlaybackFeed fans playback changes out to listeners: web pages over SSE
// (GET /api/playback/events) and TVs over the cast socket.
type PlaybackFeed struct {
	mu    sync.Mutex
	subs  map[chan PlaybackEvent]struct{}
	hooks []func(PlaybackEvent)
	last  map[uint]time.Time
	// The newest change folded into an earlier event, sent when the gap ends
	// so listeners always end up with the latest place.
	pending map[uint]*PlaybackEvent
}

// Playback is the server's one feed of playback changes.
var Playback = NewPlaybackFeed()

// playbackEventGap: a player saves its place every few seconds; listeners
// only need to hear about the same title about once per gap (the first and
// the "finished" change always go out).
const playbackEventGap = 4 * time.Second

func NewPlaybackFeed() *PlaybackFeed {
	return &PlaybackFeed{subs: map[chan PlaybackEvent]struct{}{}, last: map[uint]time.Time{}, pending: map[uint]*PlaybackEvent{}}
}

// Subscribe returns a channel of events and a function to stop listening.
// A slow listener misses events rather than holding up the others.
func (f *PlaybackFeed) Subscribe() (<-chan PlaybackEvent, func()) {
	ch := make(chan PlaybackEvent, 16)
	f.mu.Lock()
	f.subs[ch] = struct{}{}
	f.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			f.mu.Lock()
			delete(f.subs, ch)
			f.mu.Unlock()
		})
	}
}

// OnPublish runs fn (without the lock held) for every event published.
func (f *PlaybackFeed) OnPublish(fn func(PlaybackEvent)) {
	f.mu.Lock()
	f.hooks = append(f.hooks, fn)
	f.mu.Unlock()
}

// Publish sends a change to every listener. Returns false when it was folded
// into a recent event for the same title (it goes out when the gap ends).
func (f *PlaybackFeed) Publish(e PlaybackEvent) bool {
	e.Type = "progress_changed"
	if e.At.IsZero() {
		e.At = time.Now()
	}
	f.mu.Lock()
	if prev, ok := f.last[e.MediaID]; ok && !e.Completed && e.At.Sub(prev) < playbackEventGap {
		if f.pending[e.MediaID] == nil {
			wait := playbackEventGap - e.At.Sub(prev)
			id := e.MediaID
			time.AfterFunc(wait, func() {
				f.mu.Lock()
				next := f.pending[id]
				delete(f.pending, id)
				delete(f.last, id)
				f.mu.Unlock()
				if next != nil {
					next.At = time.Now()
					f.Publish(*next)
				}
			})
		}
		ev := e
		f.pending[e.MediaID] = &ev
		f.mu.Unlock()
		return false
	}
	delete(f.pending, e.MediaID)
	f.last[e.MediaID] = e.At
	if len(f.last) > 2048 {
		for id, at := range f.last {
			if e.At.Sub(at) > time.Minute {
				delete(f.last, id)
			}
		}
	}
	for ch := range f.subs {
		select {
		case ch <- e:
		default:
		}
	}
	hooks := append([]func(PlaybackEvent){}, f.hooks...)
	f.mu.Unlock()
	for _, h := range hooks {
		h(e)
	}
	return true
}
