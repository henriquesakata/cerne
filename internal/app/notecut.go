package app

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// noteCutFile is an append-only ndjson at the cache root (F-0721). It is its
// own file: in notedelivery.ndjson an older cerne would count a cut note as
// delivered.
const noteCutFile = "notecut.ndjson"

// noteCut is one binding point that listed fewer notes than it had.
type noteCut struct {
	TS      time.Time `json:"ts"`
	Card    string    `json:"card"`
	Session string    `json:"session,omitempty"`
	Shown   int       `json:"shown"`
	Cut     []string  `json:"cut"`
}

// RecordNoteCut logs the ids a binding point of card left out of its list, in
// order, after the shown ones; one that left none out logs that too, so a card
// with no line was not measured. It swallows every error, like the other logs.
func RecordNoteCut(cacheDir string, now time.Time, card, sess string, shown int, cut []string) {
	line, err := json.Marshal(noteCut{now.UTC(), card, sess, shown, append([]string{}, cut...)})
	if err != nil {
		return
	}
	appendNDJSON(filepath.Join(cacheDir, noteCutFile), append(line, '\n'))
}
