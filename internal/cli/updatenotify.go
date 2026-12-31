package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/selfupdate"
	"github.com/henriquesakata/cerne/internal/version"
)

// updateNotice is the session-start line that asks the agent to have the human
// run cerne update (F-0479): "" unless update.notify is on, the notifier is not
// switched off (CERNE_NO_UPDATE_NOTIFIER, CI), cerne update can swap this
// binary, a newer release exists, and this process is the first on the machine
// to hear of it. The only network read is the cached, short-timeout release
// check; any failure is "" (fail-open, N-0021). It changes nothing on disk but
// the check cache and the once-per-version marker.
func updateNotice(projDir string) (line string, unclaim func()) {
	none := func() {}
	if os.Getenv("CERNE_NO_UPDATE_NOTIFIER") != "" || os.Getenv("CI") != "" || !project.UpdateNotify(projDir) {
		return "", none
	}
	exe, err := updateExecutable()
	if err != nil {
		return "", none
	}
	if _, why, _ := binaryRefusal(exe); why != "" { // B-0158: every install cerne update leaves alone
		return "", none
	}
	dir, err := selfupdate.NoticeDir()
	if err != nil {
		return "", none
	}
	base := os.Getenv("CERNE_BASE_URL")
	if base == "" {
		base = selfupdate.DefaultBaseURL
	}
	tag, err := selfupdate.LatestCached(base, dir, time.Now(), 2*time.Second)
	if err != nil || !selfupdate.Newer(tag, version.Version) || !selfupdate.ClaimNotice(dir, tag) {
		return "", none
	}
	return fmt.Sprintf("cerne: cerne %s is out (this is %s): ask the human to run `cerne update` in their terminal.\n", tag, version.Version),
		func() { selfupdate.UnclaimNotice(dir, tag) }
}
