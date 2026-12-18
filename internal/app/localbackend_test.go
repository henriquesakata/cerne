package app

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// failingTransport fails the test if a connection is opened.
type failingTransport struct{ calls *atomic.Int32 }

func (f failingTransport) NewUploadPackSession(*transport.Endpoint, transport.AuthMethod) (transport.UploadPackSession, error) {
	f.calls.Add(1)
	return nil, os.ErrPermission
}
func (f failingTransport) NewReceivePackSession(*transport.Endpoint, transport.AuthMethod) (transport.ReceivePackSession, error) {
	f.calls.Add(1)
	return nil, os.ErrPermission
}

func bareBackend(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "b.git")
	if err := gitback.InitBare(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0643 crit. 1
func TestLocalBackendWithoutRemoteFourPathForms(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := t.TempDir()
	abs := filepath.Join(proj, "sub", "b.git")
	os.MkdirAll(filepath.Dir(abs), 0o755)
	if err := gitback.InitBare(abs); err != nil {
		t.Fatal(err)
	}
	inHome := filepath.Join(home, "h.git")
	if err := gitback.InitBare(inHome); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ backend, want string }{
		{abs, abs},
		{"sub/b.git", abs},
		{"file://" + abs, abs},
		{"~/h.git", inHome},
	} {
		got, ok := LocalBackendWithoutRemote(project.Config{Backend: c.backend}, proj)
		if !ok {
			t.Errorf("%q: not reported", c.backend)
			continue
		}
		if got, _ = filepath.EvalSymlinks(got); got != mustEval(t, c.want) {
			t.Errorf("%q: path %q, want %q", c.backend, got, c.want)
		}
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// F-0643 crit. 2
func TestLocalBackendWithoutRemoteStaysQuietAndOffline(t *testing.T) {
	var calls atomic.Int32
	for _, proto := range []string{"ssh", "http", "https", "file"} {
		installFailingTransport(t, proto, failingTransport{&calls})
	}
	proj := t.TempDir()
	withRemote := bareBackend(t)
	repo, err := git.PlainOpen(withRemote)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"ssh://host.invalid/x.git"}}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{"ssh://git@host.invalid/x.git", "https://host.invalid/x.git", "git@host.invalid:x.git", withRemote} {
		if p, ok := LocalBackendWithoutRemote(project.Config{Backend: b}, proj); ok {
			t.Errorf("%q reported as local without remote: %q", b, p)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("the decision opened %d connections", calls.Load())
	}
}

// F-0643 crit. 3
func TestLocalBackendWithoutRemoteSilencedByTheKey(t *testing.T) {
	b := bareBackend(t)
	cfg := project.Config{Backend: b}
	if _, ok := LocalBackendWithoutRemote(cfg, t.TempDir()); !ok {
		t.Fatal("not reported before the key")
	}
	cfg.Git.LocalBackendOK = true
	if _, ok := LocalBackendWithoutRemote(cfg, t.TempDir()); ok {
		t.Fatal("reported despite git.local_backend_ok")
	}
}

// A missing or unreadable backend folder is no warning: fail open (N-0021).
func TestLocalBackendWithoutRemoteFailsOpen(t *testing.T) {
	if _, ok := LocalBackendWithoutRemote(project.Config{Backend: "/nonexistent/x.git"}, t.TempDir()); ok {
		t.Fatal("a missing folder was reported")
	}
}

// installFailingTransport swaps go-git's transport for proto and puts the
// original back when the test ends. client.Protocols is process-wide: a
// transport left installed made every later clone of the package fail with
// "permission denied" (CI of PR #429).
func installFailingTransport(t *testing.T, proto string, tr transport.Transport) {
	t.Helper()
	orig, had := client.Protocols[proto]
	client.InstallProtocol(proto, tr)
	t.Cleanup(func() {
		if had {
			client.InstallProtocol(proto, orig)
		} else {
			client.InstallProtocol(proto, nil)
		}
	})
}

// The offline test leaves go-git's transports as it found them: a clone after
// it still works.
func TestLocalBackendOfflineTestRestoresTransports(t *testing.T) {
	before := map[string]transport.Transport{}
	for k, v := range client.Protocols {
		before[k] = v
	}
	t.Run("offline", TestLocalBackendWithoutRemoteStaysQuietAndOffline)
	for k, v := range before {
		if client.Protocols[k] != v {
			t.Errorf("transport %q not restored", k)
		}
	}
	if err := gitback.Clone(bareBackend(t), filepath.Join(t.TempDir(), "c")); err != nil {
		t.Fatalf("a clone after the offline test: %v", err)
	}
}
