// Package game storage contracts are deliberately DOM-free. Callers (the
// wasm bridge in a later layer) inject a Storage implementation; no game
// rule package may import syscall/js, localStorage or a rendering package.
package game

import (
	"errors"
	"sort"
)

// Storage is the minimal key/value contract required by game write paths.
// An empty Get result means "absent", matching localStorage.getItem(null).
type Storage interface {
	Get(key string) string
	Set(key string, value string) error
	Delete(key string) error
}

// KeyLister is an optional capability used by context collectors. It is kept
// separate so a minimal bridge does not have to enumerate storage keys.
type KeyLister interface {
	Keys() []string
}

// ErrNoStorage is returned when a nil Storage is injected into a write path.
var ErrNoStorage = errors.New("no storage injected")

// FuncStorage adapts plain callbacks to Storage without any platform import.
// Unassigned callbacks are safe no-ops that report a write/delete error.
type FuncStorage struct {
	GetFunc    func(key string) string
	SetFunc    func(key, value string) error
	DeleteFunc func(key string) error
	KeysFunc   func() []string
}

func (f FuncStorage) Get(key string) string {
	if f.GetFunc == nil {
		return ""
	}
	return f.GetFunc(key)
}

func (f FuncStorage) Set(key, value string) error {
	if f.SetFunc == nil {
		return ErrNoStorage
	}
	return f.SetFunc(key, value)
}

func (f FuncStorage) Delete(key string) error {
	if f.DeleteFunc == nil {
		return ErrNoStorage
	}
	return f.DeleteFunc(key)
}

func (f FuncStorage) Keys() []string {
	if f.KeysFunc == nil {
		return []string{}
	}
	return f.KeysFunc()
}

// MemStorage is a deterministic in-memory Storage. Keys() is sorted so
// collectors see a stable order regardless of Go map iteration.
type MemStorage struct {
	values map[string]string
}

func NewMemStorage() *MemStorage { return &MemStorage{values: map[string]string{}} }

// NewMemStorageFrom copies a seed map; the caller's map is never mutated.
func NewMemStorageFrom(seed map[string]string) *MemStorage {
	s := NewMemStorage()
	for k, v := range seed {
		s.values[k] = v
	}
	return s
}

func (m *MemStorage) Get(key string) string {
	if m == nil || m.values == nil {
		return ""
	}
	return m.values[key]
}

func (m *MemStorage) Set(key, value string) error {
	if m == nil {
		return ErrNoStorage
	}
	if m.values == nil {
		m.values = map[string]string{}
	}
	m.values[key] = value
	return nil
}

func (m *MemStorage) Delete(key string) error {
	if m == nil {
		return ErrNoStorage
	}
	delete(m.values, key)
	return nil
}

func (m *MemStorage) Keys() []string {
	out := []string{}
	if m == nil {
		return out
	}
	for key := range m.values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// WriteResult is the language-neutral metadata returned by every game write
// path. Archived keys are reported but never touched; Err carries an ordinary
// Go error so the UI may choose its own localised presentation.
type WriteResult struct {
	Key      string
	Wrote    bool
	Deleted  bool
	Archived []string
	Notices  []*Meta
	Err      error
}

// WriteCurrent writes value only at key. Every other non-empty candidate is
// an archived generation: it is reported and left byte-for-byte untouched.
func WriteCurrent(store Storage, key string, candidates []string, value string) WriteResult {
	out := WriteResult{Key: key, Archived: []string{}, Notices: []*Meta{}}
	if store == nil {
		out.Err = ErrNoStorage
		return out
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if candidate == key || candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		if store.Get(candidate) != "" {
			out.Archived = append(out.Archived, candidate)
		}
	}
	sort.Strings(out.Archived)
	if len(out.Archived) > 0 {
		out.Notices = append(out.Notices, NewMeta(NoticeOtherVersionResult, nil))
	}
	if err := store.Set(key, value); err != nil {
		out.Err = err
		return out
	}
	out.Wrote = true
	return out
}

// DeleteCurrent removes only key; archived generations are never deleted.
func DeleteCurrent(store Storage, key string, candidates []string) WriteResult {
	out := WriteResult{Key: key, Archived: []string{}, Notices: []*Meta{}}
	if store == nil {
		out.Err = ErrNoStorage
		return out
	}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		if candidate == key || candidate == "" || seen[candidate] {
			continue
		}
		seen[candidate] = true
		if store.Get(candidate) != "" {
			out.Archived = append(out.Archived, candidate)
		}
	}
	sort.Strings(out.Archived)
	if len(out.Archived) > 0 {
		out.Notices = append(out.Notices, NewMeta(NoticeOtherVersionResult, nil))
	}
	if err := store.Delete(key); err != nil {
		out.Err = err
		return out
	}
	out.Deleted = true
	return out
}

// StorageKeys returns the enumerable keys of a store, or an explicit key list
// supplied by the caller when the bridge cannot enumerate.
func StorageKeys(store Storage, explicit []string) []string {
	if explicit != nil {
		out := append([]string{}, explicit...)
		sort.Strings(out)
		return out
	}
	if list, ok := store.(KeyLister); ok {
		return list.Keys()
	}
	return []string{}
}
