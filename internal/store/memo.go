package store

import (
	"maps"
	"sync"
)

// memo is what a short command has read of the backend (F-0777): lint and next
// read the same lists many times in one run. Off unless Remember asked.
var memo struct {
	sync.Mutex
	on    int
	locks uint64 // the count KeepEvents was given, when reads were made
	reads map[memoKey]*memoRead
}

// memoKey names a read. kind is the last name of the folder it comes from
// ("works", "events"): how a write says which reads it makes old.
type memoKey struct{ kind, what string }

// memoRead is one read: its lock is held while it is made, so whoever asks for
// it meanwhile waits for it.
type memoRead struct {
	sync.Mutex
	value any
}

// Remember keeps each entity list and the event log from their first read until
// the returned func runs: a command that runs and ends, or one call of a
// long-lived process, which would not see what others write after it. Where
// KeepEvents is on too, nothing read before its count moved is used after it.
func Remember() (release func()) {
	memo.Lock()
	defer memo.Unlock()
	memo.on++
	return func() {
		memo.Lock()
		defer memo.Unlock()
		if memo.on--; memo.on == 0 {
			memo.reads = nil
		}
	}
}

// Forget makes the next read of everything go to disk: after the files of a
// clone were replaced, or before reading what will be named by its state.
func Forget() {
	memo.Lock()
	defer memo.Unlock()
	memo.reads = nil
}

// forget is Forget for what comes from the folder kind, after a write there. A
// read under way is not kept: it may have missed the write.
func forget(kind string) {
	memo.Lock()
	defer memo.Unlock()
	maps.DeleteFunc(memo.reads, func(k memoKey, _ *memoRead) bool { return k.kind == kind })
}

// remembered is load, unless what was read and is still kept. Every caller gets
// the same value: clone a slice before sorting, filtering or handing it out.
func remembered[T any](kind, what string, load func() (T, error)) (T, error) {
	r := memoAt(memoKey{kind, what})
	if r == nil {
		return load()
	}
	r.Lock()
	defer r.Unlock()
	if kept, ok := r.value.(T); ok {
		return kept, nil
	}
	v, err := load()
	if err == nil {
		r.value = v
	}
	return v, err
}

// memoAt is the read kept under k, a new one when there is none; nil when
// nothing is kept.
func memoAt(k memoKey) *memoRead {
	memo.Lock()
	on := memo.on > 0
	memo.Unlock()
	if !on {
		return nil
	}
	locks, _ := lockCount()
	memo.Lock()
	defer memo.Unlock()
	if memo.on == 0 {
		return nil
	}
	if memo.reads == nil || memo.locks != locks {
		memo.reads, memo.locks = map[memoKey]*memoRead{}, locks
	}
	if memo.reads[k] == nil {
		memo.reads[k] = &memoRead{}
	}
	return memo.reads[k]
}
