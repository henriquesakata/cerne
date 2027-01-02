package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
)

var (
	// ErrAlreadyInitialized is the sentinel for an InitLayout call on a
	// backend that already has a project.json.
	ErrAlreadyInitialized = errors.New("backend already initialized")
	// ErrUnknownIDPrefix is the sentinel for a NextID prefix with no entity subdir.
	ErrUnknownIDPrefix = errors.New("unknown id prefix")
)

const (
	projectFilename = "project.json"
	eventsSubdir    = "events"
)

// layoutSubdirsInit is every directory InitLayout creates, slash-separated.
var layoutSubdirsInit = []string{
	featuresSubdir,
	decisionsSubdir,
	referencesSubdir,
	runbooksSubdir,
	notesSubdir,
	researchSubdir,
	historicalsSubdir,
	worksSubdir,
	pendingsSubdir,
	ideasSubdir,
	handoffsSubdir,
	eventsSubdir,
	"content/features",
	"content/decisions",
	"content/references",
	"content/runbooks",
	"content/notes",
	"content/research",
	"content/artifacts",
	"content/wiki",
	"content/handoffs",
}

// idSubdirs maps a NextID prefix to its entity subdir.
var idSubdirs = map[string]string{
	"F":  featuresSubdir,
	// E- (epic) and T- (task) reuse the feature entity (F-0203): same subdir,
	// per-prefix sequences (NextID counts only files matching its own prefix).
	"E":  featuresSubdir,
	"T":  featuresSubdir,
	"B":  featuresSubdir, // bug report (T-0006)
	"D":  decisionsSubdir,
	"R":  referencesSubdir,
	"RB": runbooksSubdir,
	"N":  notesSubdir,
	"H":  historicalsSubdir,
	"W":  worksSubdir,
	"C":  capabilitiesSubdir,
	"P":  pendingsSubdir,
	"I":  ideasSubdir,
	"HO": handoffsSubdir,
	"Q":  researchSubdir, // research record (F-0548)
	"CV": caveatsSubdir,  // temporary caveat (F-0699)
}

// Project is the persisted form of project.json.
type Project struct {
	Name    string   `json:"name"`
	Modules []string `json:"modules"`
	// DocsLanguage is the language cerne scaffolds this project's documents
	// in (F-0359): "en" or "pt-BR". Empty is pt-BR, what every backend was
	// before the field existed. It lives here, not in .cernerc, because it is
	// a property of the documents: every checkout and every host that serves
	// this backend must scaffold in the same language.
	DocsLanguage string `json:"docs_language,omitempty"`
}

// DocsLanguage returns the language to scaffold documents in for the backend
// at backendDir. A missing project.json, an empty field or a value outside
// the catalog all read as Portuguese: scaffolding never fails on it.
func DocsLanguage(backendDir string) doclang.Lang {
	p, err := LoadProject(backendDir)
	if err != nil {
		return doclang.PT
	}
	l, err := doclang.Parse(p.DocsLanguage)
	if err != nil {
		return doclang.PT
	}
	return l
}

// InitLayout creates the backend directory tree (each dir with an empty
// .gitkeep) and writes project.json. ErrAlreadyInitialized when project.json
// already exists.
func InitLayout(backendDir string, p Project) error {
	projectPath := filepath.Join(backendDir, projectFilename)
	if _, err := os.Stat(projectPath); err == nil {
		return fmt.Errorf("%w: %s", ErrAlreadyInitialized, projectPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, sub := range layoutSubdirsInit {
		dir := filepath.Join(backendDir, filepath.FromSlash(sub))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), nil, 0o644); err != nil {
			return err
		}
	}
	return writeJSONFile(backendDir, projectFilename, p)
}

// LoadProject reads project.json; ErrNotFound wrapped when missing.
func LoadProject(backendDir string) (Project, error) {
	var p Project
	data, err := os.ReadFile(filepath.Join(backendDir, projectFilename))
	if errors.Is(err, os.ErrNotExist) {
		return p, fmt.Errorf("%w: %s", ErrNotFound, projectFilename)
	}
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	return p, nil
}

// SaveProject rewrites project.json whole (the rename path, F-0331).
func SaveProject(backendDir string, p Project) error {
	return writeJSONFile(backendDir, projectFilename, p)
}

// AppendEvent appends the event as one NDJSON line to
// events/<YYYY-MM>.ndjson, partitioned by ev.At in UTC.
func AppendEvent(backendDir string, ev domain.Event) error {
	ev.Payload = stampOrigin(ev.Payload)
	return AppendStampedEvent(backendDir, ev)
}

// AppendStampedEvent is AppendEvent for an event whose provenance is already in
// its payload: one written later, by another process (F-0806).
func AppendStampedEvent(backendDir string, ev domain.Event) error {
	defer forget(eventsSubdir)
	line, err := ev.MarshalNDJSON()
	if err != nil {
		return err
	}
	dir := filepath.Join(backendDir, eventsSubdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	name := ev.At.UTC().Format("2006-01") + ".ndjson"
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Origin is the chat-channel provenance (F-0323) this process writes under,
// nil outside one. Only the chat verb executor (internal/verbs.Run) sets the
// variables, and only in its child's env, so every event a tool call writes
// carries origin/conversation/turn plus the call's nonce.
func Origin() map[string]string {
	origin := os.Getenv("CERNE_ORIGIN")
	if origin == "" {
		return nil
	}
	return map[string]string{
		"origin":       origin,
		"conversation": os.Getenv("CERNE_CONVERSATION"),
		"turn":         os.Getenv("CERNE_TURN"),
		"tool_call":    os.Getenv("CERNE_TOOL_CALL"),
	}
}

// stampOrigin adds Origin to a payload. Existing keys win; the caller's map is
// never mutated.
func stampOrigin(p map[string]string) map[string]string {
	out := Origin()
	if out == nil {
		return p
	}
	maps.Copy(out, p)
	return out
}

// ReadEvents is the funnel's log: every event except idea.*, which never
// reaches an aggregation (F-0312). ReadAllEvents is the raw log, for the chat
// channel's affected ids.
func ReadEvents(backendDir string) ([]domain.Event, error) {
	all, err := ReadAllEvents(backendDir)
	if err != nil {
		return nil, err
	}
	events := all[:0]
	for _, ev := range all {
		if !strings.HasPrefix(ev.Type, domain.IdeaEventPrefix) {
			events = append(events, ev)
		}
	}
	return events, nil
}

// ReadAllEvents returns all events from events/*.ndjson in file-name then
// line order; empty slice when the dir or files are absent.
func ReadAllEvents(backendDir string) ([]domain.Event, error) {
	return readEvents(backendDir, "")
}

// ReadEventsOfType is ReadAllEvents for one type, decoding only the lines that
// carry its text (F-0717): a torn line of another type is not seen.
func ReadEventsOfType(backendDir, eventType string) ([]domain.Event, error) {
	all, err := readEvents(backendDir, eventType)
	return slices.DeleteFunc(all, func(ev domain.Event) bool { return ev.Type != eventType }), err
}

// ReadEventsOfPrefix is ReadEventsOfType for the types that start with prefix.
func ReadEventsOfPrefix(backendDir, prefix string) ([]domain.Event, error) {
	all, err := readEvents(backendDir, `"`+prefix)
	return slices.DeleteFunc(all, func(ev domain.Event) bool { return !strings.HasPrefix(ev.Type, prefix) }), err
}

// ReadEventsOfKinds is ReadEventsOfType and ReadEventsOfPrefix for several
// kinds in one pass over the log (F-0819): a kind that ends in "." is a prefix,
// any other a type.
func ReadEventsOfKinds(backendDir string, kinds ...string) ([]domain.Event, error) {
	texts := slices.Clone(kinds)
	for i, k := range kinds {
		if strings.HasSuffix(k, ".") {
			texts[i] = `"` + k
		}
	}
	all, err := readEvents(backendDir, texts...)
	return slices.DeleteFunc(all, func(ev domain.Event) bool {
		return !slices.ContainsFunc(kinds, func(k string) bool {
			return ev.Type == k || strings.HasSuffix(k, ".") && strings.HasPrefix(ev.Type, k)
		})
	}), err
}

// readEvents decodes the lines of the log that contain one of texts.
func readEvents(backendDir string, texts ...string) ([]domain.Event, error) {
	if locks, ok := lockCount(); ok {
		return readKept(backendDir, texts, locks)
	}
	events, err := remembered(eventsSubdir, strings.Join(append([]string{backendDir}, texts...), " "), func() ([]domain.Event, error) {
		files, err := remembered(eventsSubdir, "files "+backendDir, func() ([]eventFile, error) { return readEventFiles(backendDir) })
		if err != nil {
			return nil, err
		}
		return decodeEvents(files, texts)
	})
	return slices.Clone(events), err
}

// decodeEvents is the events of the lines of files that contain one of texts.
func decodeEvents(files []eventFile, texts []string) ([]domain.Event, error) {
	events := []domain.Event{}
	for _, f := range files {
		for line := range strings.SplitSeq(f.lines, "\n") {
			if strings.TrimSpace(line) == "" || !slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(line, t) }) {
				continue
			}
			ev, err := domain.UnmarshalNDJSON([]byte(line))
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.name, err)
			}
			ev.Actor = domain.ActorLabel(ev.Actor) // F-0442: read only
			if pa, ok := ev.Payload["actor"]; ok { // work.started carries the owner too
				ev.Payload["actor"] = domain.ActorLabel(pa)
			}
			events = append(events, ev)
		}
	}
	return events, nil
}

var eventReads atomic.Int64

// EventReads counts the reads of the event log this process has made from
// disk: what a test holds a screen to (F-0831).
func EventReads() int64 { return eventReads.Load() }

// eventFile is one file of the event log as it is on disk.
type eventFile struct{ name, lines string }

// readEventFiles reads the event log in file-name order; none without the dir.
func readEventFiles(backendDir string) ([]eventFile, error) {
	eventReads.Add(1)
	dir := filepath.Join(backendDir, eventsSubdir)
	dirEntries, err := os.ReadDir(dir) // sorted by filename
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []eventFile
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".ndjson") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, de.Name()))
		if err != nil {
			return nil, err
		}
		files = append(files, eventFile{de.Name(), string(data)})
	}
	return files, nil
}

// NextID returns the next sequential ID for the prefix (a key of idSubdirs:
// "F", "D", "P", "I", …),
// zero-padded to 4 digits: max existing numeric suffix + 1, or 0001 when
// the entity dir is empty or absent.
func NextID(backendDir, prefix string) (string, error) {
	subdir, ok := idSubdirs[prefix]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownIDPrefix, prefix)
	}
	dirEntries, err := os.ReadDir(filepath.Join(backendDir, filepath.FromSlash(subdir)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	maxNum := 0
	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		suffix, found := strings.CutPrefix(strings.TrimSuffix(name, ".json"), prefix+"-")
		if !found {
			continue
		}
		n, err := strconv.Atoi(suffix)
		if err != nil || n <= 0 {
			continue
		}
		if n > maxNum {
			maxNum = n
		}
	}
	if maxNum >= 9999 {
		return "", fmt.Errorf("id sequence exhausted for prefix %q", prefix)
	}
	return fmt.Sprintf("%s-%04d", prefix, maxNum+1), nil
}

// OperationalPrefixes are the backend paths whose change alone never moves the
// docs.lock pin (F-0645): agent activity, handoffs, ideas, pendings, runbook
// runs and the event log. Any other path is a document and moves it.
var OperationalPrefixes = []string{
	worksSubdir + "/", "content/works/", "content/worklogs/", "content/runs/",
	handoffsSubdir + "/", "content/handoffs/",
	ideasSubdir + "/", pendingsSubdir + "/",
	eventsSubdir + "/",
}

// IsOperationalPath reports whether a slash backend path sits under one of
// OperationalPrefixes.
func IsOperationalPath(p string) bool {
	for _, pre := range OperationalPrefixes {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// EventsSize is how many bytes the event log holds, 0 when it cannot be listed.
func EventsSize(backendDir string) int64 {
	var size int64
	entries, _ := os.ReadDir(filepath.Join(backendDir, eventsSubdir))
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			size += info.Size()
		}
	}
	return size
}
