package collections

import (
	"iter"
	"sync"
)

// SyncMap is a typed map with a lock. The original wraps sync.Map, which puts every key and value in
// an interface; the runtime cannot compare structs in there.
type SyncMap[K comparable, V any] struct {
	mu   sync.RWMutex
	dict map[K]V
}

func (s *SyncMap[K, V]) Load(key K) (value V, ok bool) {
	s.mu.RLock()
	value, ok = s.dict[key]
	s.mu.RUnlock()
	return value, ok
}

func (s *SyncMap[K, V]) Store(key K, value V) {
	s.mu.Lock()
	if s.dict == nil {
		s.dict = map[K]V{}
	}
	s.dict[key] = value
	s.mu.Unlock()
}

func (s *SyncMap[K, V]) LoadOrStore(key K, value V) (actual V, loaded bool) {
	if actual, loaded = s.Load(key); loaded {
		return actual, true
	}
	s.mu.Lock()
	actual, loaded = s.dict[key]
	if !loaded {
		if s.dict == nil {
			s.dict = map[K]V{}
		}
		s.dict[key] = value
		actual = value
	}
	s.mu.Unlock()
	return actual, loaded
}

func (s *SyncMap[K, V]) Delete(key K) {
	s.mu.Lock()
	delete(s.dict, key)
	s.mu.Unlock()
}

func (s *SyncMap[K, V]) Clear() {
	s.mu.Lock()
	clear(s.dict)
	s.mu.Unlock()
}

// Range walks a copy, so f may change the map.
func (s *SyncMap[K, V]) Range(f func(key K, value V) bool) {
	for k, v := range s.ToMap() {
		if !f(k, v) {
			break
		}
	}
}

func (s *SyncMap[K, V]) Size() int {
	s.mu.RLock()
	n := len(s.dict)
	s.mu.RUnlock()
	return n
}

func (s *SyncMap[K, V]) ToMap() map[K]V {
	s.mu.RLock()
	m := make(map[K]V, len(s.dict))
	for k, v := range s.dict {
		m[k] = v
	}
	s.mu.RUnlock()
	return m
}

func (s *SyncMap[K, V]) Keys() iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range s.ToMap() {
			if !yield(k) {
				break
			}
		}
	}
}

func (s *SyncMap[K, V]) Clone() *SyncMap[K, V] {
	return &SyncMap[K, V]{dict: s.ToMap()}
}
