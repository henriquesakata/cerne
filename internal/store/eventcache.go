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

// keptEvents is the event log a command that runs and ends has read
// (F-0822). Off unless KeepEvents asked. The events share their Payload maps
// with every reader: read them only.
var keptEvents struct {
	sync.Mutex
	locks func() uint64
	logs  map[string]*keptLog // by backend dir
}

// keptLog is the event files at the last read, the state they were in, and by
// file name what was decoded whole, then or before (F-0826).
type keptLog struct {
	sync.Mutex
	stamp   string
	files   []eventFile
	decoded map[string]decodedFile
}

// decodedFile is the text of an event file and its events.
type decodedFile struct {
	lines  string
	events []domain.Event
}

// KeepEvents keeps the decoded events until the returned func runs, while the
// event files keep their names, sizes and times and locks, the count of backend
// locks taken and clones moved to another commit, does not move: under a lock
// another process may have written before it was taken. Remember goes by the
// same count. Not for a process that lives beside other
// writers.
func KeepEvents(locks func() uint64) (release func()) {
	set := func(f func() uint64) {
		keptEvents.Lock()
		defer keptEvents.Unlock()
		keptEvents.locks, keptEvents.logs = f, map[string]*keptLog{}
	}
	set(locks)
	return func() { set(nil) }
}

// lockCount asks the count KeepEvents was given; ok is false without one.
func lockCount() (n uint64, ok bool) {
	keptEvents.Lock()
	locks := keptEvents.locks
	keptEvents.Unlock()
	if locks == nil {
		return 0, false
	}
	return locks(), true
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

// readKept is readEvents for a command that keeps the events. The files are
// opened once per state of the log, whatever the reads ask for.
func readKept(backendDir string, texts []string, locks uint64) ([]domain.Event, error) {
	keptEvents.Lock()
	log := keptEvents.logs[backendDir]
	if log == nil {
		log = &keptLog{decoded: map[string]decodedFile{}}
		keptEvents.logs[backendDir] = log
	}
	keptEvents.Unlock()
	log.Lock()
	defer log.Unlock()
	// The stamp is taken before the files are read: what is written while they
	// are read moves it, and the next read opens them again.
	stamp, err := eventStamp(backendDir, locks)
	if err != nil || stamp != log.stamp {
		files, ferr := readEventFiles(backendDir)
		if ferr != nil {
			return nil, ferr
		}
		log.stamp, log.files = stamp, files // no stamp: the next read opens them again
	}
	return log.events(texts)
}

// events is decodeEvents of the log's files, decoding of each only what came
// after the text already decoded. A file that did not just grow line by line is
// decoded whole. A file known whole answers a read of some types with all its
// events: the caller filters them.
func (log *keptLog) events(texts []string) ([]domain.Event, error) {
	n := 0
	for _, known := range log.decoded {
		n += len(known.events)
	}
	events := make([]domain.Event, 0, n)
	for _, f := range log.files {
		known := log.decoded[f.name]
		if !strings.HasPrefix(f.lines, known.lines) || !strings.HasSuffix(known.lines, "\n") {
			known = decodedFile{}
		}
		more, err := decodeEvents([]eventFile{{f.name, f.lines[len(known.lines):]}}, texts)
		if err != nil {
			return nil, err
		}
		events = append(append(events, known.events...), more...)
		if slices.Contains(texts, "") {
			log.decoded[f.name] = decodedFile{f.lines, append(slices.Clip(known.events), more...)}
		}
	}
	return events, nil
}
