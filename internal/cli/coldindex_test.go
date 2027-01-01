package cli

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// B-0197: ask and search of separate processes that all found the index
// missing build it once and all answer.
func TestColdIndexAskAndSearchBuildOnce(t *testing.T) {
	if args := os.Getenv("CERNE_TEST_COLD_ARGS"); args != "" {
		cmd := Root()
		cmd.SetArgs(strings.Split(args, "\n"))
		cmd.SetOut(os.Stdout)
		cmd.SetErr(os.Stderr)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return
	}
	projDir, _, repoDir := setupProject(t)
	newFeature(t, projDir, "Parcelamento", 1)
	dbPath := project.IndexPathForRepo(repoDir)
	if err := os.Remove(dbPath); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var kids []*exec.Cmd
	var drained []chan string
	var errs []*bytes.Buffer
	err := gitback.WithLock(gitback.LockPath(repoDir), func() error {
		for _, verb := range []string{"ask", "search", "ask"} {
			kid := exec.Command(os.Args[0], "-test.run=^TestColdIndexAskAndSearchBuildOnce$")
			kid.Env = append(os.Environ(), "CERNE_TEST_COLD_ARGS="+strings.Join([]string{verb, "parcelamento", "--dir", projDir}, "\n"))
			var stderr bytes.Buffer
			kid.Stderr = &stderr
			errs = append(errs, &stderr)
			pipe, err := kid.StdoutPipe()
			if err != nil {
				return err
			}
			if err := kid.Start(); err != nil {
				return err
			}
			kids = append(kids, kid)
			out := bufio.NewReader(pipe)
			if line, err := out.ReadString('\n'); !strings.Contains(line, "Building index") {
				t.Fatalf("%s said %q before the lock: %v", verb, line, err)
			}
			done := make(chan string, 1)
			go func() {
				rest, _ := io.ReadAll(out)
				done <- string(rest)
			}()
			drained = append(drained, done)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, kid := range kids {
		out := <-drained[i]
		if err := kid.Wait(); err != nil || !strings.Contains(out, "F-0001") {
			t.Errorf("child %d: %v\n%s%s", i, err, out, errs[i])
		}
	}
	b, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	// The file change counter of the SQLite header: one per committed write.
	if n := binary.BigEndian.Uint32(b[24:28]); n != 1 {
		t.Fatalf("index built %d times, want once", n)
	}
}
