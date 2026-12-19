package articlecache

import (
	"container/list"
	"context"
	"sync"
	"time"
)

type entry struct {
	key, html string
	expires   time.Time
}

type memory struct {
	mu          sync.Mutex
	items       map[string]*list.Element
	lru         list.List
	used, limit int
	now         func() time.Time
}

func newMemory(limit int) *memory {
	return &memory{items: make(map[string]*list.Element), limit: limit, now: time.Now}
}

func (m *memory) remove(e *list.Element) {
	v := m.lru.Remove(e).(entry)
	delete(m.items, v.key)
	m.used -= len(v.key) + len(v.html)
}

func (m *memory) get(_ context.Context, key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.items[key]
	if e == nil {
		return "", false
	}
	v := e.Value.(entry)
	if !m.now().Before(v.expires) {
		m.remove(e)
		return "", false
	}
	m.lru.MoveToFront(e)
	return v.html, true
}

func (m *memory) put(_ context.Context, key, html string, ttl time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old := m.items[key]; old != nil {
		m.remove(old)
	}
	size := len(key) + len(html)
	if size > m.limit {
		return
	}
	for m.used+size > m.limit {
		m.remove(m.lru.Back())
	}
	m.items[key] = m.lru.PushFront(entry{key, html, m.now().Add(ttl)})
	m.used += size
}

func (m *memory) close() error { return nil }
