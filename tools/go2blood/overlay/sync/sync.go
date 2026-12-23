// Package sync replaces Go's: the runtime has the locks in Blood.
package sync

import (
	"sync/atomic"
)

// A Locker is anything that can be locked.
type Locker interface {
	Lock()
	Unlock()
}

//blood:rt.native.mutex_lock
func mutexLock(p *uint32)

//blood:rt.native.mutex_try
func mutexTry(p *uint32) bool

//blood:rt.native.mutex_unlock
func mutexUnlock(p *uint32)

type Mutex struct{ state uint32 }

func (m *Mutex) Lock() { mutexLock(&m.state) }

func (m *Mutex) TryLock() bool { return mutexTry(&m.state) }

func (m *Mutex) Unlock() { mutexUnlock(&m.state) }

//blood:rt.native.rw_lock
func rwLock(p *uint32)

//blood:rt.native.rw_try_lock
func rwTryLock(p *uint32) bool

//blood:rt.native.rw_unlock
func rwUnlock(p *uint32)

//blood:rt.native.rw_read_lock
func rwReadLock(p *uint32)

//blood:rt.native.rw_try_read
func rwTryRead(p *uint32) bool

//blood:rt.native.rw_read_unlock
func rwReadUnlock(p *uint32)

type RWMutex struct{ state uint32 }

func (rw *RWMutex) Lock() { rwLock(&rw.state) }

func (rw *RWMutex) TryLock() bool { return rwTryLock(&rw.state) }

func (rw *RWMutex) Unlock() { rwUnlock(&rw.state) }

func (rw *RWMutex) RLock() { rwReadLock(&rw.state) }

func (rw *RWMutex) TryRLock() bool { return rwTryRead(&rw.state) }

func (rw *RWMutex) RUnlock() { rwReadUnlock(&rw.state) }

// RLocker gives a Locker that locks for reading.
func (rw *RWMutex) RLocker() Locker { return (*rlocker)(rw) }

type rlocker RWMutex

func (r *rlocker) Lock() { rwReadLock(&r.state) }

func (r *rlocker) Unlock() { rwReadUnlock(&r.state) }

//blood:rt.native.group_add
func groupAdd(p *uint32, n int)

//blood:rt.native.group_wait
func groupWait(p *uint32)

// WaitGroup is a counter and the number of goroutines that wait for it to get to 0.
type WaitGroup struct{ count, waiting uint32 }

func (wg *WaitGroup) Add(delta int) { groupAdd(&wg.count, delta) }

func (wg *WaitGroup) Done() { groupAdd(&wg.count, -1) }

func (wg *WaitGroup) Wait() { groupWait(&wg.count) }

func (wg *WaitGroup) Go(f func()) {
	wg.Add(1)
	go func() {
		f()
		wg.Done()
	}()
}

//blood:rt.native.cond_wait
func condWait(called *uint32, number uint32)

//blood:rt.native.cond_signal
func condSignal(called, waiting *uint32, all bool)

// Cond gives numbers to those who wait, and calls them in this order.
type Cond struct {
	L               Locker
	waiting, called uint32
}

func NewCond(l Locker) *Cond { return &Cond{L: l} }

func (c *Cond) Wait() {
	number := atomic.AddUint32(&c.waiting, 1)
	c.L.Unlock()
	condWait(&c.called, number)
	c.L.Lock()
}

func (c *Cond) Signal() { condSignal(&c.called, &c.waiting, false) }

func (c *Cond) Broadcast() { condSignal(&c.called, &c.waiting, true) }

type Once struct {
	done atomic.Bool
	m    Mutex
}

func (o *Once) Do(f func()) {
	if !o.done.Load() {
		o.doSlow(f)
	}
}

func (o *Once) doSlow(f func()) {
	o.m.Lock()
	defer o.m.Unlock()
	if !o.done.Load() {
		defer o.done.Store(true)
		f()
	}
}

func OnceFunc(f func()) func() {
	var once Once
	return func() { once.Do(f) }
}

func OnceValue[T any](f func() T) func() T {
	var once Once
	var result T
	return func() T {
		once.Do(func() { result = f() })
		return result
	}
}

func OnceValues[T1, T2 any](f func() (T1, T2)) func() (T1, T2) {
	var once Once
	var r1 T1
	var r2 T2
	return func() (T1, T2) {
		once.Do(func() { r1, r2 = f() })
		return r1, r2
	}
}

// Pool keeps values for later use. If another goroutine is using it, Get and Put do not wait: then
// Get makes a new value and Put drops the old one.
type Pool struct {
	New   func() any
	m     Mutex
	items []any
}

func (p *Pool) Get() any {
	if p.m.TryLock() {
		if n := len(p.items); n > 0 {
			x := p.items[n-1]
			p.items = p.items[:n-1]
			p.m.Unlock()
			return x
		}
		p.m.Unlock()
	}
	if p.New != nil {
		return p.New()
	}
	return nil
}

func (p *Pool) Put(x any) {
	if x != nil && p.m.TryLock() {
		p.items = append(p.items, x)
		p.m.Unlock()
	}
}

// Map is a map with a lock, and a copy of it that is read without one: threads that take a lock only to read still wait for each
// other, because they all write to it. The copy is made again after as many reads that needed the lock as the map has keys.
type Map struct {
	m      RWMutex
	dict   map[any]*entry
	copy   atomic.Pointer[readOnly]
	misses atomic.Uint32
}

// An entry has nil if its key was deleted. It is written only by those who have the lock.
type entry struct{ value atomic.Pointer[any] }

type readOnly struct {
	dict   map[any]*entry
	behind atomic.Bool // The map has got a key since then.
}

func (m *Map) Load(key any) (value any, ok bool) {
	if c := m.copy.Load(); c != nil {
		if e := c.dict[key]; e != nil {
			if v := e.value.Load(); v != nil {
				return *v, true
			}
		}
		if !c.behind.Load() {
			return nil, false
		}
	}
	m.m.RLock()
	e := m.dict[key]
	size := len(m.dict)
	m.m.RUnlock()
	if int(m.misses.Add(1)) > size {
		m.renew()
	}
	if e != nil {
		if v := e.value.Load(); v != nil {
			return *v, true
		}
	}
	return nil, false
}

func (m *Map) renew() {
	m.m.Lock()
	defer m.m.Unlock()
	if int(m.misses.Load()) <= len(m.dict) {
		return
	}
	m.misses.Store(0)
	c := &readOnly{dict: make(map[any]*entry, len(m.dict))}
	for k, e := range m.dict {
		c.dict[k] = e
	}
	m.copy.Store(c)
}

// get returns the value for those who have the lock.
func (m *Map) get(key any) (value any, ok bool) {
	if e := m.dict[key]; e != nil {
		return *e.value.Load(), true
	}
	return nil, false
}

// set stores a value for those who have the lock.
func (m *Map) set(key, value any) {
	if e := m.dict[key]; e != nil {
		e.value.Store(&value)
		return
	}
	if m.dict == nil {
		m.dict = map[any]*entry{}
	}
	e := &entry{}
	e.value.Store(&value)
	m.dict[key] = e
	if c := m.copy.Load(); c != nil {
		c.behind.Store(true)
	}
}

// remove deletes a key for those who have the lock.
func (m *Map) remove(key any) {
	if e := m.dict[key]; e != nil {
		e.value.Store(nil)
		delete(m.dict, key)
	}
}

func (m *Map) Store(key, value any) { m.Swap(key, value) }

func (m *Map) Swap(key, value any) (previous any, loaded bool) {
	m.m.Lock()
	previous, loaded = m.get(key)
	m.set(key, value)
	m.m.Unlock()
	return previous, loaded
}

func (m *Map) LoadOrStore(key, value any) (actual any, loaded bool) {
	if actual, loaded = m.Load(key); loaded {
		return actual, true
	}
	m.m.Lock()
	defer m.m.Unlock()
	if actual, loaded = m.get(key); loaded {
		return actual, true
	}
	m.set(key, value)
	return value, false
}

func (m *Map) LoadAndDelete(key any) (value any, loaded bool) {
	m.m.Lock()
	value, loaded = m.get(key)
	m.remove(key)
	m.m.Unlock()
	return value, loaded
}

func (m *Map) Delete(key any) { m.LoadAndDelete(key) }

func (m *Map) CompareAndSwap(key, old, new any) (swapped bool) {
	m.m.Lock()
	defer m.m.Unlock()
	if v, ok := m.get(key); !ok || v != old {
		return false
	}
	m.set(key, new)
	return true
}

func (m *Map) CompareAndDelete(key, old any) (deleted bool) {
	m.m.Lock()
	defer m.m.Unlock()
	if v, ok := m.get(key); !ok || v != old {
		return false
	}
	m.remove(key)
	return true
}

// Range goes over a copy of the keys, so that f can call anything.
func (m *Map) Range(f func(key, value any) bool) {
	m.m.RLock()
	keys := make([]any, 0, len(m.dict))
	entries := make([]*entry, 0, len(m.dict))
	for k, e := range m.dict {
		keys = append(keys, k)
		entries = append(entries, e)
	}
	m.m.RUnlock()
	for i, e := range entries {
		if v := e.value.Load(); v != nil && !f(keys[i], *v) {
			break
		}
	}
}

// Clear leaves the entries alone: who reads the old copy without the lock would see that some are gone and others not yet.
func (m *Map) Clear() {
	m.m.Lock()
	m.dict = nil
	m.copy.Store(nil)
	m.m.Unlock()
}
