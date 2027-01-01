package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// F-0457 criterion 1: the two accepted forms, in canonical shape.
func TestNormalizeTriggers(t *testing.T) {
	got, err := NormalizeTriggers([]string{
		" edit:ui/dist/** ", "edit:./docs.lock", `edit:ui\src\app.tsx`,
		"bash:git   tag", "bash:git tag", "", "bash:glab mr create",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"edit:ui/dist/**", "edit:docs.lock", "edit:ui/src/app.tsx", "bash:git tag", "bash:glab mr create"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, err := NormalizeTriggers(nil); err != nil || got != nil {
		t.Fatalf("nil in: got %q, %v", got, err)
	}
}

// F-0457 criterion 1: every refusal names its sentinel and yields no partial result.
func TestNormalizeTriggersRefusals(t *testing.T) {
	cases := []struct {
		in   string
		want error
	}{
		{"read:x", ErrTriggerKind},
		{"ui/**", ErrTriggerKind},
		{"edit:/etc/passwd", ErrTriggerPath},
		{"edit:C:/repo/x", ErrTriggerPath},
		{"edit:../other/x", ErrTriggerPath},
		{"edit:ui/../x", ErrTriggerPath},
		{"edit:ui/*.ts", ErrTriggerPath},
		{"edit:**", ErrTriggerPath},
		{"edit:ui/", ErrTriggerPath},
		{"edit:", ErrTriggerEmpty},
		{"bash:", ErrTriggerEmpty},
		{"bash:   ", ErrTriggerEmpty},
		{"bash:git tag && git push", ErrTriggerWords},
		{"bash:echo;ls", ErrTriggerWords},
		{"bash:(git)", ErrTriggerWords},
		{"bash:a|b", ErrTriggerWords},
	}
	for _, c := range cases {
		got, err := NormalizeTriggers([]string{"bash:git tag", c.in})
		if !errors.Is(err, c.want) {
			t.Errorf("%q: err = %v, want %v", c.in, err, c.want)
		}
		if got != nil {
			t.Errorf("%q: partial result %q", c.in, got)
		}
	}
}

func TestMatchGlob(t *testing.T) {
	cases := []struct {
		glob, path string
		want       bool
	}{
		{"docs.lock", "docs.lock", true},
		{"docs.lock", "x/docs.lock", false},
		{"ui/dist/**", "ui/dist/index.html", true},
		{"ui/dist/**", "ui/dist/assets/a.js", true},
		{"ui/dist/**", "ui/distro/a.js", false},
		{"ui/dist/**", "ui/dist", false},
	}
	for _, c := range cases {
		if got := MatchGlob(c.glob, c.path); got != c.want {
			t.Errorf("MatchGlob(%q, %q) = %v", c.glob, c.path, got)
		}
	}
}

// F-0457 criterion 4: an exact path outranks a dir/** glob; bash triggers never match a path.
func TestPathTriggerScore(t *testing.T) {
	cases := []struct {
		trig, rel string
		want      int
	}{
		{"edit:ui/dist/index.html", "ui/dist/index.html", 2},
		{"edit:ui/dist/**", "ui/dist/index.html", 1},
		{"edit:ui/src/**", "ui/dist/index.html", 0},
		{"bash:ui/dist/index.html", "ui/dist/index.html", 0},
	}
	for _, c := range cases {
		if got := PathTriggerScore(c.trig, c.rel); got != c.want {
			t.Errorf("PathTriggerScore(%q, %q) = %d, want %d", c.trig, c.rel, got, c.want)
		}
	}
}

// F-0457 criterion 6: consecutive words of the command, split by spaces and
// shell operators; never inside a longer word.
func TestCommandTriggerWords(t *testing.T) {
	cases := []struct {
		trig, cmd string
		want      int
	}{
		{"bash:git tag", "git tag v0.14.0", 2},
		{"bash:git tag", "cd x && git tag -a v1", 2},
		{"bash:git tag", "cd x&&git tag", 2},
		{"bash:git tag", "(git tag)", 2},
		{"bash:git tag", "git tags", 0},
		{"bash:git tag", "git log --tag", 0},
		{"bash:git tag", "git -C x tag", 0},
		{"bash:cerne import", "./bin/cerne import", 2},
		{"bash:cerne import", "x/cerne-import", 0},
		{"bash:glab mr create", "glab mr create --fill\n", 3},
		{"edit:git tag", "git tag", 0},
		{"bash:git tag", "", 0},
	}
	for _, c := range cases {
		if got := CommandTriggerWords(c.trig, c.cmd); got != c.want {
			t.Errorf("CommandTriggerWords(%q, %q) = %d, want %d", c.trig, c.cmd, got, c.want)
		}
	}
}

// F-0748 crit. 1: a note also says it holds always, or only for who looks for
// its subject; subject stands alone and a caveat takes neither.
func TestNormalizeNoteTriggers(t *testing.T) {
	for _, c := range []struct {
		in, want []string
	}{
		{[]string{" always ", "always"}, []string{"always"}},
		{[]string{"subject"}, []string{"subject"}},
		{[]string{"always", "bash:git  tag"}, []string{"always", "bash:git tag"}},
		{nil, nil},
	} {
		got, err := NormalizeNoteTriggers(c.in)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q, %v; want %q", c.in, got, err, c.want)
		}
	}
	for _, c := range []struct {
		in   []string
		want error
	}{
		{[]string{"subject", "edit:a"}, ErrTriggerSubject},
		{[]string{"always", "subject"}, ErrTriggerSubject},
		{[]string{"never"}, ErrTriggerKind},
		{[]string{"always:x"}, ErrTriggerKind},
		{[]string{"edit:"}, ErrTriggerEmpty},
	} {
		if got, err := NormalizeNoteTriggers(c.in); !errors.Is(err, c.want) || got != nil {
			t.Errorf("%q: got %q, %v; want %v", c.in, got, err, c.want)
		}
	}
	for _, in := range []string{"always", "subject"} {
		if _, err := NormalizeTriggers([]string{in}); !errors.Is(err, ErrTriggerKind) {
			t.Errorf("caveat trigger %q: %v, want ErrTriggerKind", in, err)
		}
	}
}

// F-0748 crit. 1: joining notes never yields subject beside another condition;
// the other condition, which shows the note in more places, stays.
func TestUnionTriggersDropsSubject(t *testing.T) {
	for _, c := range []struct{ in, want []string }{
		{[]string{"subject"}, []string{"subject"}},
		{[]string{"subject", "edit:a"}, []string{"edit:a"}},
		{[]string{"bash:x", "subject", "always"}, []string{"bash:x", "always"}},
	} {
		if got := UnionTriggers(slices.Clone(c.in)); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

// F-0748 crit. 12: a bash: trigger matches the command that runs, not text that
// only shows up inside an argument, a heredoc, a comment or in the middle of
// another command's arguments.
func TestCommandTriggerWordsStaysFast(t *testing.T) { // the hook runs it on every command
	for _, cmd := range []string{"sudo " + strings.Repeat("-n 1 ", 3000) + "x", strings.Repeat("docker run ", 3000), strings.Repeat("$(", 3000), strings.Repeat("sudo ", 3000)} {
		start := time.Now()
		CommandTriggerWords("bash:git tag", cmd)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%.20q… took %s", cmd, d)
		}
	}
}

// F-0748 crit. 12
func TestCommandTriggerWordsRunning(t *testing.T) {
	const trig = "bash:git tag"
	runs := []string{
		"git tag", "cd x; git tag", "cd x && git tag", "false || git tag", "echo y | git tag", "sleep 1 & git tag",
		"cd x\ngit tag", "cd x && \\\ngit tag", "echo $(git tag)", "v=$(git tag -l)", `echo "now: $(git tag)"`, "echo `git tag`",
		"A=1 B='two words' git tag", "sudo git tag", "sudo -u root git tag", "env -i A=1 git tag", "env -u A -u B git tag",
		"rtk git tag", "rtk proxy git tag", "nohup git tag &", "time git tag", "caffeinate -i git tag", "nice -n 10 git tag",
		"timeout 30s git tag", "command git tag", "exec git tag", "echo v1 | xargs -n 1 git tag",
		"if true; then git tag; fi", "for i in 1; do git tag; done", "{ git tag; }", "! git tag", "/usr/bin/git tag",
		"sh -c 'git tag'", `bash -lc "cd x && git tag"`, `eval "git tag"`, "docker run --rm -v a:b img git tag",
		"docker exec c sh -c 'git tag'", "ssh host 'git tag'", `find . -maxdepth 0 -exec git tag \;`,
		"cat <<EOF > f\ntext\nEOF\ngit tag", "git tag # done", `git "tag"`,
		"ssh host git tag", "ssh -p 22 host git tag", "bash -o pipefail -c 'git tag'", "bash -c -- 'git tag'", "2>&1 git tag", "> out.log git tag",
		"git tag 2>&1 | tail", "git tag &> f", "docker compose exec app git tag", "docker compose run --rm app git tag", "kubectl exec -it p -n ns -- git tag",
		"watch -n 5 git tag", "flock /tmp/l git tag", "pnpm exec git tag", "yarn git tag", "npm exec -- git tag", "uv run git tag", "python3 -m git tag",
		"bash <<'EOF'\ncd x\ngit tag\nEOF", "ssh host <<EOF\ngit tag\nEOF", `echo $'it\'s'; git tag`, "echo $((1<<2))\ngit tag", "diff <(git tag) f", `echo "a" && git tag`,
	}
	for _, cmd := range runs {
		if got := CommandTriggerWords(trig, cmd); got != 2 {
			t.Errorf("runs %q: got %d, want 2", cmd, got)
		}
	}
	silent := []string{
		"echo git tag", "echo 'git tag'", `git commit -m "git tag"`, `git commit -m "run: git tag; done"`,
		"grep -rn git tag .", "rtk proxy grep 'git tag' f", `rg "x && git tag" .`,
		"cat <<EOF\ngit tag\nEOF", "cat > f <<-'END'\n\tgit tag\n\tEND", "git commit -m \"$(cat <<'EOF'\nfix\n\ngit tag\nEOF\n)\"",
		"ls # ; git tag", "python3 -c 'git tag'", "sh -c 'echo git tag'", "echo $(date) git tag", "git -C x tag",
		"docker run img echo git tag", `echo $'a\' ; git tag'`, "bash script.sh <<EOF\ngit tag\nEOF", "echo > git tag",
	}
	for _, cmd := range silent {
		if got := CommandTriggerWords(trig, cmd); got != 0 {
			t.Errorf("silent %q: got %d, want 0", cmd, got)
		}
	}
	for _, c := range []struct{ trig, cmd string }{
		{"bash:quickstart-check.sh", "sh scripts/quickstart-check.sh"},
		{"bash:quickstart-check.sh", "bash -x ./scripts/quickstart-check.sh --all"},
		{"bash:cerne feature new", `go run ./cmd/cerne feature new "x"`},
		{"bash:grep", "rtk proxy grep -rn x ."},
		{"bash:rtk gain", "rtk gain --history"},
		{"bash:go test", "rtk proxy go test ./internal/domain 2>&1 | tail -5"},
		{"bash:docker run", "docker run --rm img true"},
		{"bash:gitleaks", "npx gitleaks detect"},
	} {
		if got := CommandTriggerWords(c.trig, c.cmd); got == 0 {
			t.Errorf("%q must fire on %q", c.trig, c.cmd)
		}
	}
}

// A command that only redirects does not take the place of the ssh that reads
// the heredoc: the bash: trigger of the remote script still matches.
//
// F-0823 crit. 10
func TestCommandTriggerInAHeredocBeforeARedirect(t *testing.T) {
	for _, opening := range []string{"; > done.flag", " && >ok", " | > out", " > log", "; (> x)"} {
		command := "ssh host bash <<'EOF'" + opening + "\ngit push\nEOF"
		if CommandTriggerWords("bash:git push", command) == 0 {
			t.Errorf("no match: %q", command)
		}
	}
}
