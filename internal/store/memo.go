package store

import (
	"slices"
	"sync"
)

// memo is what a short command has read of the backend (F-0777): lint and next
// read the same lists many times in one run. Off unless Remember asked.
var memo struct {
	sync.Mutex
	on    int
	lists map[string]any
}

// Remember keeps each entity list and the event log from their first read until
// the returned func runs: a command that runs and ends, or one call of a
// long-lived process, which would not see what others write after it.
func Remember() (release func()) {
	memo.Lock()
	defer memo.Unlock()
	memo.on++
	return func() {
		memo.Lock()
		defer memo.Unlock()
		if memo.on--; memo.on == 0 {
			memo.lists = nil
		}
	}
}

// Forget makes the next read go to disk: after a write, or before reading what
// will be named by the backend's state.
func Forget() {
	memo.Lock()
	defer memo.Unlock()
	memo.lists = nil
}

// remembered is load, unless key was loaded and is still kept. The caller gets
// its own slice to sort and filter.
func remembered[T any](key string, load func() ([]T, error)) ([]T, error) {
	memo.Lock()
	kept, ok := memo.lists[key].([]T)
	memo.Unlock()
	if ok {
		return slices.Clone(kept), nil
	}
	list, err := load()
	memo.Lock()
	defer memo.Unlock()
	if err == nil && memo.on > 0 {
		if memo.lists == nil {
			memo.lists = map[string]any{}
		}
		memo.lists[key] = slices.Clone(list)
	}
	return list, err
}
