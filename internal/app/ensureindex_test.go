package app

import (
	"bufio"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
)

// indexWrites is the file change counter of the SQLite header: one per
// committed write, so a cold index built once reads 1.
func indexWrites(t *testing.T, dbPath string) uint32 {
	t.Helper()
	b, err := os.ReadFile(dbPath)
	if err != nil || len(b) < 28 {
		t.Fatalf("read %s: %d bytes, %v", dbPath, len(b), err)
	}
	return binary.BigEndian.Uint32(b[24:28])
}

// coldIndex is a backend with one note and no search index.
func coldIndex(t *testing.T) (repoDir, dbPath string) {
	t.Helper()
	_, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, saveNote(repoDir, "N-0001", "primeira")); err != nil {
		t.Fatal(err)
	}
	dbPath = project.IndexPathForRepo(repoDir)
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}
	return repoDir, dbPath
}

// B-0197: questions of separate processes that all found the index missing
// build it once.
func TestEnsureIndexAcrossProcessesBuildsOnce(t *testing.T) {
	if repo := os.Getenv("CERNE_TEST_ENSURE_REPO"); repo != "" {
		err := EnsureIndex(repo, os.Getenv("CERNE_TEST_ENSURE_DB"), func() time.Time {
			fmt.Println("missing")
			return time.Time{}
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	repoDir, dbPath := coldIndex(t)
	var kids []*exec.Cmd
	err := gitback.WithLock(gitback.LockPath(repoDir), func() error {
		for range 3 {
			kid := exec.Command(os.Args[0], "-test.run=^TestEnsureIndexAcrossProcessesBuildsOnce$")
			kid.Env = append(os.Environ(), "CERNE_TEST_ENSURE_REPO="+repoDir, "CERNE_TEST_ENSURE_DB="+dbPath)
			out, err := kid.StdoutPipe()
			if err != nil {
				return err
			}
			if err := kid.Start(); err != nil {
				return err
			}
			kids = append(kids, kid)
			if line, err := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(line) != "missing" {
				return fmt.Errorf("child said %q: %v", line, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, kid := range kids {
		if err := kid.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if n := indexWrites(t, dbPath); n != 1 {
		t.Fatalf("index built %d times, want once", n)
	}
}

// B-0197: a busy database says nothing about its tables, so it starts no
// rebuild.
func TestEnsureIndexBusyDoesNotRebuild(t *testing.T) {
	repoDir, dbPath := coldIndex(t)
	if err := EnsureIndex(repoDir, dbPath, nil); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`BEGIN EXCLUSIVE`); err != nil {
		t.Fatal(err)
	}
	err = EnsureIndex(repoDir, dbPath, func() time.Time {
		t.Error("a busy index was announced as missing")
		return time.Time{}
	})
	if err != nil {
		t.Fatalf("EnsureIndex on a busy index: %v", err)
	}
	if _, err := db.Exec(`ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if n := indexWrites(t, dbPath); n != 1 {
		t.Fatalf("index built %d times, want once", n)
	}
}

// B-0197: a question that waited for the build of its own process finds the
// index ready and needs no backend lock, which another command may hold.
func TestEnsureIndexAfterTheWaitTakesNoLock(t *testing.T) {
	repoDir, dbPath := coldIndex(t)
	building := new(sync.Mutex)
	building.Lock()
	indexBuilding.Store(dbPath, building)
	missing, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- EnsureIndex(repoDir, dbPath, func() time.Time { close(missing); return time.Time{} })
	}()
	<-missing
	if err := index.Rebuild(repoDir, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	err := gitback.WithLock(gitback.LockPath(repoDir), func() error {
		building.Unlock()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			return errors.New("still waiting for the backend lock with the index ready")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}
