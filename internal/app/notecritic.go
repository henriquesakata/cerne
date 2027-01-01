package app

import (
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
)

// criticFile is an append-only ndjson at the cache root (F-0780). It is its
// own file: in notedelivery.ndjson an older cerne would count a note the
// critic read as delivered to the agent that builds.
const criticFile = "notecritic.ndjson"

// channelCritic is the channel and the context of a line of criticFile.
const channelCritic = "critic"

// RecordCriticNotes logs the notes the critic's bundle of card listed. It
// swallows every error, like the other logs (N-0021).
func RecordCriticNotes(cacheDir string, now time.Time, card string, ids []string) {
	contexts := map[string]string{}
	for _, id := range ids {
		contexts[id] = channelCritic
	}
	recordNoteLines(filepath.Join(cacheDir, criticFile), now, channelCritic, card, "", "", ids, contexts, nil, false)
}

// CriticDeliveries is how many times each note went to a critic.
func CriticDeliveries(cacheDir string) map[string]int {
	out := map[string]int{}
	for _, d := range criticLines(cacheDir) {
		out[d.Note]++
	}
	return out
}

// criticNotes is the notes that went to the critic of card, each once. The ids
// come from a file anyone can edit: only a note's id goes on.
func criticNotes(cacheDir, card string) []string {
	seen := map[string]bool{}
	for _, d := range criticLines(cacheDir) {
		if id := domain.CanonicalID(d.Note); domain.CanonicalID(d.Target) == card && noteIDRe.MatchString(id) {
			seen[id] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// criticLines is the valid lines of criticFile; an unreadable one is empty.
func criticLines(cacheDir string) []noteDelivery {
	lines, _ := decodeLines(filepath.Join(cacheDir, criticFile), time.Time{}, func(d noteDelivery) bool { return d.Note != "" })
	return lines
}
