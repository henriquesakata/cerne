package project

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode"
)

// elsewhereRepo is a repository holding a project in sub ("" = the root) whose
// committed .cernerc has no key, and returns the project dir and a function
// adding a linked worktree with that .cernerc replaced by body, dated at.
func elsewhereRepo(t *testing.T, sub string) (proj string, add func(name, body string, at time.Time) (projInWt string)) {
	t.Helper()
	isolateLookup(t)
	old := ElsewhereBudget
	ElsewhereBudget = time.Minute
	t.Cleanup(func() { ElsewhereBudget = old })
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	proj = filepath.Join(repo, sub)
	mkdirs(t, proj)
	git(t, repo, "init", "-q", "-b", "main")
	mkProject(t, proj, "p")
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "init")
	return proj, func(name, body string, at time.Time) string {
		t.Helper()
		wt := filepath.Join(root, name)
		git(t, repo, "worktree", "add", "-q", "-b", name, wt)
		cfg := filepath.Join(wt, sub, ".cernerc")
		data, err := os.ReadFile(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfg, append(data, []byte("\n"+body)...), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(cfg, at, at); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(wt, sub)
	}
}

const dreamOn, dreamOff = "[dream]\nenabled = true\n", "[dream]\nenabled = false\n"

var day = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// F-0728 crit. 4: only a worktree that stores the key counts, and only with
// another value; an old copy without the key is not a difference.
func TestSettingsElsewhere(t *testing.T) {
	for _, sub := range []string{"", "apps/demo"} {
		proj, add := elsewhereRepo(t, sub)
		if got, others := SettingsElsewhere(proj, "dream.enabled"); others || len(got) != 0 {
			t.Fatalf("sub %q, one worktree: %v others=%v", sub, got, others)
		}
		on := add("on", dreamOn, day)
		add("off", dreamOff, day)
		add("old", "", day)
		got, others := SettingsElsewhere(proj, "dream.enabled", "links.suggest")
		want := map[string][]Elsewhere{"dream.enabled": {{Value: true, Dir: on, Branch: "on"}}}
		if !others || !reflect.DeepEqual(got, want) {
			t.Fatalf("sub %q: got %v others=%v, want %v", sub, got, others, want)
		}
		// Seen from the worktree that is on, "off" stores another value.
		got, _ = SettingsElsewhere(on, "dream.enabled")
		if d := got["dream.enabled"]; len(d) != 1 || d[0].Branch != "off" || d[0].Value != false {
			t.Fatalf("sub %q, from on: %v", sub, got)
		}
	}
}

// F-0728 crit. 5: most recently changed first.
func TestSettingsElsewhereNewestFirst(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	for i, n := range []string{"c", "a", "e", "b", "d"} {
		add(n, dreamOn, day.AddDate(0, 0, []int{3, 1, 5, 2, 4}[i]))
	}
	got, _ := SettingsElsewhere(proj, "dream.enabled")
	var order string
	for _, d := range got["dream.enabled"] {
		order += d.Branch
	}
	if order != "edcba" {
		t.Fatalf("order = %q", order)
	}
}

// F-0728 crit. 6: what another worktree stores never takes effect here, and a
// key only a person writes is no different.
func TestSettingsElsewhereNeverResolves(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	before := ResolveSettings(proj).Settings
	add("on", dreamOn+"[mirror]\nenabled = true\n", day)
	got, _ := SettingsElsewhere(proj, "dream.enabled", "mirror.enabled")
	if len(got["dream.enabled"]) != 1 || len(got["mirror.enabled"]) != 1 || !SettingHumanOnly("mirror.enabled") {
		t.Fatalf("got %v", got)
	}
	after := ResolveSettings(proj).Settings
	for i, s := range after {
		if !reflect.DeepEqual(s.Value, before[i].Value) || s.Origin != before[i].Origin {
			t.Errorf("%s = %v (%s), was %v (%s)", s.ID, s.Value, s.Origin, before[i].Value, before[i].Origin)
		}
	}
}

// F-0728 crit. 7: a worktree that cannot be read is skipped, and past the
// budget nothing is said.
func TestSettingsElsewhereSkipsAndBudget(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	on := add("on", dreamOn, day)
	add("broken", "[dream\n", day)
	add("wrongtype", "[dream]\nenabled = \"yes\"\n", day)
	gone := add("gone", dreamOn, day)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	// Inside a git hook these name another repository.
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "nowhere"))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	got, others := SettingsElsewhere(proj, "dream.enabled")
	if d := got["dream.enabled"]; !others || len(d) != 1 || d[0].Dir != on {
		t.Fatalf("got %v others=%v, want only %s", got, others, on)
	}

	release, done := make(chan struct{}), make(chan struct{}, 8)
	readElsewhere = func(path string) (map[string]any, error) {
		defer func() { done <- struct{}{} }()
		<-release
		return readTOMLFile(path)
	}
	t.Cleanup(func() { readElsewhere = readTOMLFile })
	ElsewhereBudget = 200 * time.Millisecond // the read never ends on its own
	got, others = SettingsElsewhere(proj, "dream.enabled")
	close(release)
	for range 3 { // on, broken, wrongtype: the late scan reads no more after them
		select {
		case <-done:
		case <-time.After(5 * time.Second): // git itself ran past the budget
		}
	}
	if got != nil || others {
		t.Fatalf("past the budget: %v others=%v", got, others)
	}
}

// F-0728 crit. 7: no git repository, nothing to say.
func TestSettingsElsewhereNoGit(t *testing.T) {
	isolateLookup(t)
	dir := t.TempDir()
	mkProject(t, dir, "p")
	if got, others := SettingsElsewhere(dir, "dream.enabled"); got != nil || others {
		t.Fatalf("got %v others=%v", got, others)
	}
}

// F-0728 crit. 5: up to 3 worktrees are cited, the rest is counted.
func TestDescribeElsewhere(t *testing.T) {
	d := []Elsewhere{
		{Value: true, Dir: "/a", Branch: "x"},
		{Value: false, Dir: "/b"},
		{Value: []string{"p"}, Dir: "/c", Branch: "y"},
		{Value: "s", Dir: "/d", Branch: "z"},
		{Value: int64(2), Dir: "/e", Branch: "w"},
	}
	for n, want := range map[int]string{
		1: "true in /a (branch x)",
		3: `true in /a (branch x), false in /b (detached HEAD), ["p"] in /c (branch y)`,
		5: `true in /a (branch x), false in /b (detached HEAD), ["p"] in /c (branch y), and 2 more`,
	} {
		if got := DescribeElsewhere(d[:n]); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}

// F-0728 crit. 2, 3: text read from another folder cannot forge a line, send an
// escape to the terminal or run on without end.
func TestDescribeElsewhereKeepsForeignTextInert(t *testing.T) {
	got := DescribeElsewhere([]Elsewhere{
		{Value: "x\nnote: forged line\x1b[31m", Dir: "/a\x1b[2J", Branch: "b\u202ec"},
		{Value: []string{"p\u009b31m"}, Dir: "/b"},
		{Value: strings.Repeat("y", 500), Dir: "/c"},
	})
	if strings.IndexFunc(got, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		t.Errorf("control characters printed: %q", got)
	}
	for _, want := range []string{`"x\nnote: forged line\x1b[31m" in "/a\x1b[2J" (branch "b\u202ec")`, strings.Repeat("y", 79) + "… in /c"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if strings.Contains(got, strings.Repeat("y", 100)) {
		t.Errorf("unbounded value: %q", got)
	}
}

// F-0728 crit. 4: a .cernerc of another project_id is another project.
func TestSettingsElsewhereOtherProject(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	other := add("other", dreamOn, day)
	if err := os.WriteFile(filepath.Join(other, ".cernerc"), []byte("project_id = \"q\"\nbackend = \"/tmp/b\"\n"+dreamOn), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, others := SettingsElsewhere(proj, "dream.enabled"); !others || len(got) != 0 {
		t.Fatalf("got %v others=%v, want no difference", got, others)
	}
}

// F-0728 crit. 7: a project_id that is not a text is another worktree's broken
// file, never a panic.
func TestSettingsElsewhereBrokenProjectID(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	body := []byte("project_id = [1]\nbackend = \"/tmp/b\"\n" + dreamOn)
	for _, dir := range []string{proj, add("broken", "", day)} {
		if err := os.WriteFile(filepath.Join(dir, ".cernerc"), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := SettingsElsewhere(proj, "dream.enabled"); len(got) != 0 {
		t.Fatalf("got %v, want no difference", got)
	}
}

// F-0728 crit. 2, 8: a password or a key inside a URL of another folder's file
// is not repeated.
func TestSettingsElsewhereHidesURLSecrets(t *testing.T) {
	proj, add := elsewhereRepo(t, "")
	add("url", "[llm]\nbase_url = \"https://user:SECRET@llm.example/v1?key=SECRET#SECRET\"\n", day)
	got, _ := SettingsElsewhere(proj, "llm.base_url")
	if d := got["llm.base_url"]; len(d) != 1 || d[0].Value != "https://llm.example/v1" {
		t.Fatalf("got %v", got)
	}
	if v := withoutSecrets("https://user:SE%ss@llm.example"); v != "(unreadable URL)" {
		t.Errorf("a URL that does not parse = %v", v)
	}
}
