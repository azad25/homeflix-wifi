package external

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// A service owns its caches. Values are immutable. Never store streams,
// credentials, watch history or a response from a failed upstream request.
type memoryCache struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	recent  list.List
	bytes   int
	flight  singleflight.Group
}
type cacheEntry struct {
	key   string
	data  []byte
	until time.Time
}

func (m *memoryCache) get(key string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.entries[key]; e != nil {
		v := e.Value.(cacheEntry)
		if time.Now().Before(v.until) {
			m.recent.MoveToFront(e)
			return v.data
		}
		m.remove(e)
	}
	return nil
}
func (m *memoryCache) remove(e *list.Element) {
	v := m.recent.Remove(e).(cacheEntry)
	m.bytes -= len(v.data)
	delete(m.entries, v.key)
}
func (m *memoryCache) load(ctx context.Context, key string, ttl time.Duration, budget int, fetch func() ([]byte, error)) ([]byte, error) {
	if data := m.get(key); data != nil {
		return data, nil
	}
	done := m.flight.DoChan(key, func() (any, error) {
		if data := m.get(key); data != nil {
			return data, nil
		}
		data, err := fetch()
		if err != nil || len(data) == 0 || len(data) > budget {
			return data, err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.entries == nil {
			m.entries = map[string]*list.Element{}
		}
		m.entries[key] = m.recent.PushFront(cacheEntry{key, data, time.Now().Add(ttl)})
		m.bytes += len(data)
		for m.bytes > budget || m.recent.Len() > 512 {
			m.remove(m.recent.Back())
		}
		return data, nil
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if r.Err != nil {
			return nil, r.Err
		}
		return r.Val.([]byte), nil
	}
}

// Re-evaluate publication, availability and all feed permissions on every hit.
// A new scan or settings change creates a new namespace, even within the TTL.
func (s *service) pageKey(query string) (string, error) {
	var sources []Source
	if err := s.db.Where("enabled AND published AND coalesce(offline,0)=0").Order("id").Find(&sources).Error; err != nil {
		return "", err
	}
	for i := range sources {
		sources[i].HealthAt = 0
		sources[i].Failures = 0
	}
	b, err := json.Marshal(sources)
	return fmt.Sprintf("%x:%x", sha256.Sum256(b), sha256.Sum256([]byte(query))), err
}

type catalogPage struct {
	Items []viewerItem `json:"items"`
	More  bool         `json:"more"`
}

func (s *service) overlayActivity(items []viewerItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uint, len(items))
	for i, v := range items {
		ids[i] = v.ID
	}
	var rows []activity
	if err := s.db.Where("item_id IN ?", ids).Find(&rows).Error; err != nil {
		return err
	}
	for i := range items {
		v := &items[i]
		for _, a := range rows {
			if a.SourceID == v.SourceID && a.ItemID == v.ID {
				v.Saved, v.Position, v.Duration, v.Played = a.Saved, a.Position, a.Duration, a.Played
			}
		}
	}
	return nil
}
