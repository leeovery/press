package job

import "sync"

// Memo holds what a run reads once and its steps share, every copy of the
// job too: what's slow to read again, as xcodebuild's build settings, or
// asks App Store Connect again. The zero Memo holds nothing yet.
type Memo struct {
	mu     sync.Mutex // guards values
	values map[any]any
}

// Remember is what m holds for key, read by read the first time it's asked
// for; a read that fails is read again when it's next asked for. A nil m
// holds nothing, so each asking reads. A key is of a type a package keeps
// to itself, so each key holds one type of value; the read runs outside
// the lock, so two askings at once may both read.
func Remember[K comparable, V any](m *Memo, key K, read func() (V, error)) (V, error) {
	if m == nil {
		return read()
	}
	m.mu.Lock()
	held, found := m.values[key].(V)
	m.mu.Unlock()
	if found {
		return held, nil
	}
	v, err := read()
	if err != nil {
		return v, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.values == nil {
		m.values = map[any]any{}
	}
	m.values[key] = v
	return v, nil
}
