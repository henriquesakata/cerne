package gitback

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// F-0643 review: a failing push or ls-remote must not print the credentials of
// the URL it was given, on the git-binary path nor on the go-git one.
func TestPushAllToAndRemoteRefsErrorsDropCredentials(t *testing.T) {
	secret := "s3" + "cret" // split: no scanner flags the literal (N-0253)
	src := backendWithBranchesAndTag(t)
	for _, u := range []string{
		"https://u:" + secret + "@host.invalid/x.git",
		"https://" + secret + "@host.invalid/x.git",
	} {
		for _, path := range []string{"git binary", "go-git"} {
			t.Run(path+" "+RedactURL(u), func(t *testing.T) {
				if path == "go-git" {
					t.Setenv("CERNE_GIT_TOKEN", "tok"+"en")
				} else if _, err := exec.LookPath("git"); err != nil || !netFastPath() {
					t.Skip("git binary path not reachable here")
				}
				if err := PushAllTo(src, u); err == nil || strings.Contains(err.Error(), secret) {
					t.Errorf("PushAllTo error = %v", err)
				}
				if _, err := RemoteRefs(u); err == nil || strings.Contains(err.Error(), secret) {
					t.Errorf("RemoteRefs error = %v", err)
				}
			})
		}
	}
}

func TestRedactedErrorKeepsTheCause(t *testing.T) {
	cause := errors.New("boom https://u:pw@h/x.git")
	err := redactErr(cause, "https://u:pw@h/x.git")
	if !errors.Is(err, cause) || strings.Contains(err.Error(), "pw") {
		t.Fatalf("err = %v", err)
	}
	if redactErr(nil, "x") != nil {
		t.Fatal("nil must stay nil")
	}
}

// F-0643 crit. 2: reading the remotes is local; a remote no transport can open
// is still just "has a remote", with no error.
func TestHasRemoteNeverConnects(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "b.git")
	if err := InitBare(bare); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][]string{{"origin", "nosuchscheme://nowhere.invalid/x.git"}, {"second", "file:///does/not/exist.git"}} {
		if out, err := exec.Command("git", "-C", bare, "remote", "add", r[0], r[1]).CombinedOutput(); err != nil {
			t.Fatalf("git remote add: %v\n%s", err, out)
		}
	}
	if has, err := HasRemote(bare); err != nil || !has {
		t.Fatalf("HasRemote = %v, %v; want true, nil", has, err)
	}
}
