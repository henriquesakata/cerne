package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamMachineAt makes this process one machine: its pseudonym comes from the
// user and the host, as `cerne work` derives it (F-0442).
func dreamMachineAt(t *testing.T, user, host string) string {
	t.Helper()
	t.Setenv("USER", user)
	t.Setenv("CERNE_ACTOR", "")
	t.Setenv("CLAUDECODE", "")
	old := hostname
	hostname = func() (string, error) { return host, nil }
	t.Cleanup(func() { hostname = old })
	return MachineActor()
}

// dreamSecondClone is another machine's clone of the same backend, with its own project dir.
func dreamSecondClone(t *testing.T, origin string) (repo, proj string) {
	t.Helper()
	base := t.TempDir()
	repo, proj = filepath.Join(base, "repo"), filepath.Join(base, "proj")
	if err := gitback.Clone(origin, repo); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := project.SaveLock(proj, project.Lock{Version: 1, Backend: origin}); err != nil {
		t.Fatal(err)
	}
	return repo, proj
}

// dreamLocalPass is the pass of a machine whose project has the given sessions, each saying text.
func dreamLocalPass(t *testing.T, proj string, text string, ids ...string) DreamPass {
	t.Helper()
	root := t.TempDir()
	for _, id := range ids {
		dreamTranscript(t, root, proj, "", id, time.Hour, dreamSaid(text+" ("+id+")"))
	}
	pass, err := BuildDreamPass(t.TempDir(), proj, []string{root}, dreamNow, 7)
	if err != nil || len(pass.Sessions) != len(ids) {
		t.Fatalf("pass = %+v, %v", pass, err)
	}
	return pass
}

// F-0633 crit. 1
func TestShareDreamDigests_WritesTheNewOnesInOneCommitWithMachineDateAndWho(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	machine := dreamMachineAt(t, "ana", "mac-ana")
	t.Setenv("CERNE_ACTOR", "ana")
	pass := dreamLocalPass(t, proj, "always run go test", "sa", "sb")
	before := strings.Count(gitOut(t, repo, "log", "--oneline"), "\n")

	n, _, err := ShareDreamDigests(repo, proj, t.TempDir(), pass)
	if err != nil || n != 2 {
		t.Fatalf("shared %d, %v; want 2", n, err)
	}
	if after := strings.Count(gitOut(t, repo, "log", "--oneline"), "\n"); after != before+1 {
		t.Fatalf("%d commits after, %d before; want exactly one more", after, before)
	}
	got, bad, err := store.LoadDreamDigests(repo, "", dreamNow.AddDate(0, 0, -7), dreamNow)
	if err != nil || len(bad) != 0 || len(got) != 2 {
		t.Fatalf("backend digests = %+v, %v, %v", got, bad, err)
	}
	for _, d := range got {
		if d.Machine != machine || d.RanBy != "ana" || d.Date.IsZero() || !strings.Contains(d.Text, "always run go test") {
			t.Errorf("digest = %+v; want machine %s, ran by ana, a date and the text", d, machine)
		}
		if !strings.HasPrefix(machine, "m-") || strings.Contains(d.Machine, "ana") || strings.Contains(d.Machine, "mac-ana") {
			t.Errorf("the machine id %q is not anonymous", d.Machine)
		}
	}
	if n, _, err := ShareDreamDigests(repo, proj, t.TempDir(), pass); err != nil || n != 0 {
		t.Fatalf("second share = %d, %v; want 0: the digests are already there", n, err)
	}
	if after := strings.Count(gitOut(t, repo, "log", "--oneline"), "\n"); after != before+1 {
		t.Fatal("a second share made a commit")
	}
}

// F-0633 crit. 2
func TestShareDreamDigests_APlantedTokenReachesNoFileOfTheBackendClone(t *testing.T) {
	repo, proj, origin := newFeatureBackend(t)
	dreamMachineAt(t, "ana", "mac-ana")
	const token = "ghp_abcdefghij" + "klmnopqrstuvwxyz0123456789"
	const slack = "xoxb-12345678" + "90-abcdefghijklmnop"
	root := t.TempDir()
	for _, id := range []string{"sa", "sb"} {
		dreamTranscript(t, root, proj, "", id, time.Hour,
			dreamSaid("deploy with GITHUB_TOKEN="+token+" and password=hunter2"),
			dreamSaid("then use "+slack),
			`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"x","content":"raw command output with `+token+` in it"}]}}`)
	}
	pass, err := BuildDreamPass(t.TempDir(), proj, []string{root}, dreamNow, 7)
	if err != nil || len(pass.Sessions) != 2 {
		t.Fatalf("pass = %+v, %v", pass, err)
	}
	if n, _, err := ShareDreamDigests(repo, proj, t.TempDir(), pass); err != nil || n != 2 {
		t.Fatalf("shared %d, %v", n, err)
	}
	secrets := []string{token, slack, "hunter2"}
	_ = filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, _ := os.ReadFile(p)
		for _, s := range secrets {
			if strings.Contains(string(b), s) {
				t.Errorf("%q is in the backend file %s", s, p)
			}
		}
		return nil
	})
	// the history too: every blob of every commit, in the clone and in the shared origin
	for _, dir := range []string{repo, origin} {
		log := gitOut(t, dir, "log", "-p", "--all")
		for _, s := range secrets {
			if strings.Contains(log, s) {
				t.Errorf("%q is in the git history of %s", s, dir)
			}
		}
	}
	// and the record holds the digest and nothing of the transcript's own shape
	raw, _ := os.ReadFile(filepath.Join(repo, "dream", "digests", MachineActor(), "sa.json"))
	if strings.Contains(string(raw), "tool_result") || strings.Contains(string(raw), "raw command output") {
		t.Fatalf("the shared record holds transcript text: %s", raw)
	}
}

// F-0633 crit. 2
func TestShareDreamDigests_ACutDigestStaysUnderTheSizeCap(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	dreamMachineAt(t, "ana", "mac-ana")
	pass := DreamPass{Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow,
		Sessions: []DreamSession{{ID: "big", Date: dreamNow.Add(-time.Hour), Text: strings.Repeat("The person said a long line. ", 20000)}}}
	if n, _, err := ShareDreamDigests(repo, proj, t.TempDir(), pass); err != nil || n != 1 {
		t.Fatalf("shared %d, %v", n, err)
	}
	info, err := os.Stat(filepath.Join(repo, "dream", "digests", MachineActor(), "big.json"))
	if err != nil || info.Size() > store.DreamDigestMaxBytes {
		t.Fatalf("the shared record is %v bytes (%v); want at most %d", info, err, store.DreamDigestMaxBytes)
	}
}

// dreamTwoMachines: machine A (2 sessions) and B (2 sessions) share one backend; each shared its digests.
type dreamMachines struct {
	repoA, projA, repoB, projB string
	idA, idB                   string
}

func dreamShareFromTwoMachines(t *testing.T, said string) dreamMachines {
	t.Helper()
	repoA, projA, origin := newFeatureBackend(t)
	repoB, projB := dreamSecondClone(t, origin)
	m := dreamMachines{repoA: repoA, projA: projA, repoB: repoB, projB: projB}
	m.idA = dreamMachineAt(t, "ana", "mac-ana")
	t.Setenv("CERNE_ACTOR", "ana")
	if _, _, err := ShareDreamDigests(repoA, projA, t.TempDir(), dreamLocalPass(t, projA, said, "a1", "a2")); err != nil {
		t.Fatal(err)
	}
	m.idB = dreamMachineAt(t, "bia", "pc-bia")
	t.Setenv("CERNE_ACTOR", "bia")
	if _, _, err := ShareDreamDigests(repoB, projB, t.TempDir(), dreamLocalPass(t, projB, said, "b1", "b2")); err != nil {
		t.Fatal(err)
	}
	return m
}

// F-0633 crit. 3
func TestAddRemoteDreamDigests_ASplitPatternReachesThreeAndTheExcerptNamesItsMachine(t *testing.T) {
	m := dreamShareFromTwoMachines(t, "always run go test, never make test")
	// back on A: its own two sessions are local, B's two come from the backend
	dreamMachineAt(t, "ana", "mac-ana")
	t.Setenv("CERNE_ACTOR", "ana")
	pass := dreamLocalPass(t, m.projA, "always run go test, never make test", "a1", "a2")
	if len(pass.Sessions) != 2 {
		t.Fatalf("local sessions = %d", len(pass.Sessions))
	}
	AddRemoteDreamDigests(&pass, m.repoA)
	if pass.Remote != 2 || len(pass.Sessions) != 4 || pass.RemoteLeftOut != 0 {
		t.Fatalf("pass = %d remote, %d sessions, %d left out; want 2, 4, 0 (A's own digests in the backend are not read twice)", pass.Remote, len(pass.Sessions), pass.RemoteLeftOut)
	}
	prompt := BuildDreamPrompt("en", pass, nil, nil, "", "answer.json")
	if !strings.Contains(prompt, "=== Session b1 (machine "+m.idB+") ===") {
		t.Fatalf("the prompt does not show where session b1 ran:\n%s", prompt)
	}
	quote := func(id string) RawDreamExcerpt {
		return RawDreamExcerpt{id, "always run go test, never make test (" + id + ")"}
	}
	raw := []RawDreamProposal{dreamRaw(func(r *RawDreamProposal) { r.Excerpts = []RawDreamExcerpt{quote("a1"), quote("a2"), quote("b1")} })}
	// 2 here + 1 there is 3; the other machine's quote is checked against its digest
	got, dropped, err := FilterDreamProposals(m.repoA, pass, nil, raw)
	if err != nil || len(got) != 1 || got[0].Count != 3 {
		t.Fatalf("kept %+v, dropped %v, %v; want one proposal over 3 sessions", got, dropped, err)
	}
	var remote *store.DreamExcerpt
	for i, e := range got[0].Excerpts {
		if e.Session == "b1" {
			remote = &got[0].Excerpts[i]
		}
		if e.Session == "a1" && e.Machine != "" {
			t.Errorf("a local excerpt carries a machine: %+v", e)
		}
	}
	if remote == nil || remote.Machine != m.idB {
		t.Fatalf("excerpts = %+v; want b1's to name machine %s", got[0].Excerpts, m.idB)
	}
	forged := []RawDreamProposal{dreamRaw(func(r *RawDreamProposal) {
		r.Excerpts = []RawDreamExcerpt{quote("a1"), quote("a2"), {"b1", "text B never said"}}
	})}
	if got, dropped, _ := FilterDreamProposals(m.repoA, pass, nil, forged); len(got) != 0 || dropped[DreamDropExcerpt] != 1 {
		t.Fatalf("a forged quote of a remote digest: kept %v, dropped %v; want it dropped", got, dropped)
	}
}

// F-0633 crit. 3
func TestAddRemoteDreamDigests_ReadsOnlyTheWindowByTheStoredDateAndNeverFailsThePass(t *testing.T) {
	m := dreamShareFromTwoMachines(t, "always run go test, never make test")
	dir := filepath.Join(m.repoB, "dream", "digests", m.idB)
	if err := store.SaveDreamDigest(m.repoB, store.DreamDigest{Machine: m.idB, Session: "old", Date: dreamNow.AddDate(0, 0, -40), Text: "The person said:\n- old news\n"}); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{nope"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "huge.json"), []byte(strings.Repeat("x", store.DreamDigestMaxBytes+1)), 0o644)
	if _, err := gitback.CommitAndPush(m.repoB, "bad digests"); err != nil {
		t.Fatal(err)
	}
	// the old file's time says "fresh": the window goes by the date in the record
	now := time.Now()
	_ = os.Chtimes(filepath.Join(dir, "old.json"), now, now)
	dreamMachineAt(t, "ana", "mac-ana")
	pass := DreamPass{Days: 7, Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow}
	AddRemoteDreamDigests(&pass, m.repoA)
	ids := []string{}
	for _, s := range pass.Sessions {
		ids = append(ids, s.ID)
		if s.ID == "old" {
			t.Error("a digest dated outside the window was read")
		}
	}
	if pass.Remote != 2 || pass.RemoteLeftOut != 2 || !strings.Contains(pass.RemoteWhy, "broken.json") || !strings.Contains(pass.RemoteWhy, "huge.json") {
		t.Fatalf("pass = %d remote (%v), %d left out, why %q; want b1 and b2 read, the 2 bad ones named", pass.Remote, ids, pass.RemoteLeftOut, pass.RemoteWhy)
	}
}

// F-0633 crit. 4
func TestFilterDreamProposals_APersonalProposalCountsOnlyTheSessionsOfWhoRunsThePass(t *testing.T) {
	m := dreamShareFromTwoMachines(t, "always answer in Portuguese")
	dreamMachineAt(t, "ana", "mac-ana")
	t.Setenv("CERNE_ACTOR", "ana")
	pass := dreamLocalPass(t, m.projA, "always answer in Portuguese", "a1", "a2")
	AddRemoteDreamDigests(&pass, m.repoA)
	quote := func(id string) RawDreamExcerpt {
		return RawDreamExcerpt{id, "always answer in Portuguese (" + id + ")"}
	}
	mk := func(scope string) []RawDreamProposal {
		return []RawDreamProposal{dreamRaw(func(r *RawDreamProposal) {
			r.Scope = scope
			r.Excerpts = []RawDreamExcerpt{quote("a1"), quote("a2"), quote("b1"), quote("b2")}
		})}
	}
	// the same four sessions: a project pattern counts all of them, a personal one only Ana's own two
	if got, _, _ := FilterDreamProposals(m.repoA, pass, nil, mk("project")); len(got) != 1 || got[0].Count != 4 {
		t.Fatalf("project proposal = %+v; want 4 sessions", got)
	}
	if got, dropped, _ := FilterDreamProposals(m.repoA, pass, nil, mk("personal")); len(got) != 0 || dropped[DreamDropFewSessions] != 1 {
		t.Fatalf("personal proposal kept %+v, dropped %v; want it dropped for too few sessions (2 of her own)", got, dropped)
	}
	// a third session of her own makes it a personal pattern, and the other person's are still not counted
	pass.Sessions = append(pass.Sessions, DreamSession{ID: "a3", Text: "The person said:\n- always answer in Portuguese (a3)\n"})
	raw := mk("personal")
	raw[0].Excerpts = append(raw[0].Excerpts, quote("a3"))
	if got, _, _ := FilterDreamProposals(m.repoA, pass, nil, raw); len(got) != 1 || got[0].Count != 3 || len(got[0].Sessions) != 3 {
		t.Fatalf("personal proposal = %+v; want 3 sessions, Ana's own", got)
	}
}

// F-0633 crit. 2
func TestShareDreamDigests_AHomePathLeavesWithoutTheLogin(t *testing.T) {
	repo, proj, origin := newFeatureBackend(t)
	dreamMachineAt(t, "ana", "mac-ana")
	login := "ana" + "lovelace"
	text := "The person said:\n- cd /Users/" + login + "/proj && make\n- ls /home/" + login + "/src\n- type C:\\Users\\" + login + "\\proj\\a.go and C:/Users/" + login + "/b\n"
	pass := DreamPass{Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow, Sessions: []DreamSession{{ID: "p1", Date: dreamNow.Add(-time.Hour), Text: text}}}
	if n, _, err := ShareDreamDigests(repo, proj, t.TempDir(), pass); err != nil || n != 1 {
		t.Fatalf("shared %d, %v", n, err)
	}
	for _, dir := range []string{repo, origin} {
		if log := gitOut(t, dir, "log", "-p", "--all"); strings.Contains(log, login) {
			t.Fatalf("the login is in the history of %s", dir)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(repo, "dream", "digests", MachineActor(), "p1.json"))
	for _, want := range []string{"cd ~/proj ", "ls ~/src", "type ~\\\\proj\\\\a.go and ~/b"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("shared record lacks %q:\n%s", want, raw)
		}
	}
}

// F-0633 crit. 1
func TestShareDreamDigests_OneInvalidSessionIdIsSkippedAndTheRestShared(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	dreamMachineAt(t, "ana", "mac-ana")
	day := dreamNow.Add(-time.Hour)
	pass := DreamPass{Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow, Sessions: []DreamSession{
		{ID: "good", Date: day, Text: "The person said:\n- a\n"},
		{ID: "../evil", Date: day, Text: "The person said:\n- b\n"},
		{ID: "good-too", Date: day, Text: "The person said:\n- c\n"},
	}}
	n, skipped, err := ShareDreamDigests(repo, proj, t.TempDir(), pass)
	if err != nil || n != 2 || len(skipped) != 1 || skipped[0] != "../evil" {
		t.Fatalf("shared %d, skipped %v, %v; want 2 shared and ../evil skipped", n, skipped, err)
	}
	if !store.HasDreamDigest(repo, MachineActor(), "good") || !store.HasDreamDigest(repo, MachineActor(), "good-too") {
		t.Fatal("the valid sessions were not shared")
	}
}

// F-0633 crit. 3
func TestAddRemoteDreamDigests_ADuplicateSessionIdIsListedAsLeftOut(t *testing.T) {
	m := dreamShareFromTwoMachines(t, "always run go test, never make test")
	dreamMachineAt(t, "ana", "mac-ana")
	pass := DreamPass{Days: 7, Since: dreamNow.AddDate(0, 0, -7), Until: dreamNow,
		Sessions: []DreamSession{{ID: "b1", Text: "The person said:\n- local b1\n"}}}
	AddRemoteDreamDigests(&pass, m.repoA)
	if pass.Remote != 1 || pass.RemoteLeftOut != 1 || !strings.Contains(pass.RemoteWhy, m.idB+"/b1.json (same session id as another source)") {
		t.Fatalf("pass = %d remote, %d left out, why %q; want b2 read and b1 listed as a duplicate", pass.Remote, pass.RemoteLeftOut, pass.RemoteWhy)
	}
}
