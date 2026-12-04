package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEntityPathRefusesMalformedID pins B-0034: an id that is not PREFIX-NNNN
// never reaches a path. "../../entities/features/F-0001" resolves back to the
// real F-0001.json, so a load by it used to succeed and a write keyed by it
// landed outside its directory.
func TestEntityPathRefusesMalformedID(t *testing.T) {
	dir := t.TempDir()
	if err := SaveFeature(dir, testFeature("F-0001")); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	for _, id := range []string{"../../entities/features/F-0001", "F-0001/../F-0001", "", "..", "f-0001"} {
		if _, err := LoadFeature(dir, id); !errors.Is(err, errInvalidID) || !errors.Is(err, ErrNotFound) {
			t.Errorf("LoadFeature(%q) err = %v, want errInvalidID wrapping ErrNotFound", id, err)
		}
		if err := DeleteReference(dir, id); !errors.Is(err, errInvalidID) {
			t.Errorf("DeleteReference(%q) err = %v, want errInvalidID", id, err)
		}
	}
	f := testFeature("../../content/F-0001")
	if err := SaveFeature(dir, f); !errors.Is(err, errInvalidID) {
		t.Errorf("SaveFeature(%q) err = %v, want errInvalidID", f.ID, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "content", "F-0001.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a malformed id wrote outside entities/: stat err = %v", err)
	}
	if _, err := LoadFeature(dir, "F-0001"); err != nil {
		t.Errorf("LoadFeature(F-0001) = %v, a well-formed id must still load", err)
	}
}

// TestEntityIDBounds pins F-0565 crit. 1: an id past the bounds (prefix of 1-4
// letters, number of 4-6 digits) is refused before it becomes a file name, so a
// long id is a missing entity, not an ENAMETOOLONG that names the clone path.
// Every id cerne mints stays valid.
func TestEntityIDBounds(t *testing.T) {
	long := strings.Repeat("1", 5000)
	wide := strings.Repeat("A", 5000)
	for _, id := range []string{"F-0001", "RB-0001", "HO-0001", "N-999999", "ABCD-0001"} {
		if !ValidEntityID(id) {
			t.Errorf("ValidEntityID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"F-0001", "B-0034", "F-999999"} {
		if !ValidFeatureID(id) {
			t.Errorf("ValidFeatureID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"N-1234567", "N-" + long, "ABCDE-0001", wide + "-0001"} {
		if ValidEntityID(id) {
			t.Errorf("ValidEntityID(%.20q…) = true, want false", id)
		}
	}
	for _, id := range []string{"F-1234567", "F-" + long} {
		if ValidFeatureID(id) {
			t.Errorf("ValidFeatureID(%.20q…) = true, want false", id)
		}
	}
	dir := t.TempDir()
	for _, id := range []string{"F-" + long, wide + "-0001"} {
		if _, err := LoadFeature(dir, id); !errors.Is(err, errInvalidID) || !errors.Is(err, ErrNotFound) {
			t.Errorf("LoadFeature(%.20q…) err = %.120v, want errInvalidID wrapping ErrNotFound", id, err)
		}
		if _, err := LoadNote(dir, id); !errors.Is(err, errInvalidID) {
			t.Errorf("LoadNote(%.20q…) err = %.120v, want errInvalidID", id, err)
		}
	}
}
