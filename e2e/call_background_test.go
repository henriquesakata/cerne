package e2e_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0781 crit. 1, 4: the compile a push leaves running is logged as background,
// the push the agent waited on is not. The real binary spawns the real child.
func TestBackgroundCompileIsMarkedInTheCallLog(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "cerne")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "../cmd/cerne").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest) // the compile fails fast; its line is what matters
	}))
	defer srv.Close()
	proj := compileOnPushProject(t, srv.URL)
	writeReal(t, featureDir(t, proj), "spec.md", "Motor")
	out, err := exec.Command(bin, "push", "--dir", proj).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Wiki recompiling in background") {
		t.Fatalf("push: %v\n%s", err, out)
	}
	logs := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "*", "calllog.ndjson")
	marked := map[string]bool{}
	// The child is nobody's to wait on: poll for its line, with room to spare.
	for i := 0; i < 1200; i++ {
		paths, _ := filepath.Glob(logs)
		for _, p := range paths {
			raw, _ := os.ReadFile(p)
			for _, l := range strings.Split(string(raw), "\n") {
				var c app.CallRecord
				if json.Unmarshal([]byte(l), &c) == nil && c.Command != "" {
					marked[c.Command] = c.Background
				}
			}
		}
		if _, ok := marked["compile"]; ok {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if bg, ok := marked["compile"]; !ok || !bg || marked["push"] {
		t.Fatalf("lines (command: background) = %v, want a background compile and a push that is not", marked)
	}
}
