package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/henriquesakata/cerne/internal/domain"
)

// keptEvents is the event log a command that runs and ends has decoded
// (F-0822). Off unless KeepEvents asked. The events share their Payload maps
// with every reader: read them only.
var keptEvents struct {
	sync.Mutex
	locks func() uint64
	logs  map[string]keptRead
}

// keptRead is one decode and the state of the log it was made from.
type keptRead struct {
	stamp  string
	events []domain.Event
}

// KeepEvents keeps the decoded events until the returned func runs, while the
// event files keep their names, sizes and times and locks, the count of backend
// lock acquisitions, does not move: under a lock another process may have
// written before it was taken. Not for a process that lives beside other
// writers.
func KeepEvents(locks func() uint64) (release func()) {
	set := func(f func() uint64) {
		keptEvents.Lock()
		defer keptEvents.Unlock()
		keptEvents.locks, keptEvents.logs = f, map[string]keptRead{}
	}
	set(locks)
	return func() { set(nil) }
}

// eventStamp is the state of the event log: the lock count and each file's
// name, size and modification time.
func eventStamp(backendDir string, locks uint64) (string, error) {
	dir := filepath.Join(backendDir, eventsSubdir)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintln(&b, locks)
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".ndjson") {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, de.Name()))
		if err != nil {
			return "", err
		}
		fmt.Fprintln(&b, de.Name(), info.Size(), info.ModTime().UnixNano())
	}
	return b.String(), nil
}

// readKept is readEvents for a command that keeps the events.
func readKept(backendDir, text string, locks uint64) ([]domain.Event, error) {
	stamp, stampErr := eventStamp(backendDir, locks) // taken before the files are read
	key, whole := backendDir+"\x00"+text, backendDir+"\x00"
	if stampErr == nil {
		// The whole log answers a read of some types too: the caller filters it.
		if events, ok := keptAt(stamp, key, whole); ok {
			return events, nil
		}
	}
	files, err := readEventFiles(backendDir)
	if err != nil {
		return nil, err
	}
	events, err := decodeEvents(files, text)
	if err == nil && stampErr == nil {
		keptEvents.Lock()
		defer keptEvents.Unlock()
		keptEvents.logs[key] = keptRead{stamp, slices.Clone(events)}
	}
	return events, err
}

// keptAt is the events kept under one of keys at stamp, in a slice of the
// caller's own.
func keptAt(stamp string, keys ...string) ([]domain.Event, bool) {
	keptEvents.Lock()
	defer keptEvents.Unlock()
	for _, k := range keys {
		if r, ok := keptEvents.logs[k]; ok && r.stamp == stamp {
			return slices.Clone(r.events), true
		}
	}
	return nil, false
}
