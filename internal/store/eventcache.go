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
	logs  map[string]keptLog // by backend dir
}

// keptLog is one read of the event files and the state they were in: the files
// until the whole log is decoded, then its events alone.
type keptLog struct {
	stamp  string
	files  []eventFile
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
		keptEvents.locks, keptEvents.logs = f, map[string]keptLog{}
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

// readKept is readEvents for a command that keeps the events. The files are
// opened once per state of the log, whatever the reads ask for.
func readKept(backendDir string, texts []string, locks uint64) ([]domain.Event, error) {
	// The stamp is taken before the files are read: what is written while they
	// are read moves it, and the next read opens them again.
	stamp, err := eventStamp(backendDir, locks)
	if err != nil {
		files, err := readEventFiles(backendDir)
		if err != nil {
			return nil, err
		}
		return decodeEvents(files, texts)
	}
	log := keptAt(backendDir, stamp)
	if log.events != nil { // it answers a read of some types too: the caller filters it
		return slices.Clone(log.events), nil
	}
	if log.files == nil {
		if log.files, err = readEventFiles(backendDir); err != nil {
			return nil, err
		}
	}
	events, err := decodeEvents(log.files, texts)
	if err == nil && slices.Contains(texts, "") {
		log.events, log.files = slices.Clone(events), nil
	}
	keptEvents.Lock()
	defer keptEvents.Unlock()
	keptEvents.logs[backendDir] = log
	return events, err
}

// keptAt is what is kept of backendDir's log at stamp; only the stamp when the
// log moved or was never read.
func keptAt(backendDir, stamp string) keptLog {
	keptEvents.Lock()
	defer keptEvents.Unlock()
	if log := keptEvents.logs[backendDir]; log.stamp == stamp {
		return log
	}
	return keptLog{stamp: stamp}
}
