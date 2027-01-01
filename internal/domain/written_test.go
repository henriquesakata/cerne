package domain

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// writtenTree answers for the paths of the table: the folders, and the files
// that are there.
func writtenTree(p string) (isDir, exists bool) {
	switch p {
	case "/p", "/p/a", "/p/b", "/p/dir", "/q":
		return true, true
	case "/p/Makefile":
		return false, true
	}
	return false, false
}

// TestWrittenPaths: each row is a command and what it writes, run from /p.
// A row that counts sits beside the one that narrowly does not.
//
// F-0823 crit. 2, 3, 4
func TestWrittenPaths(t *testing.T) {
	cases := []struct{ name, command, want string }{
		// Redirections.
		{"redirect", `echo x > out.txt`, "/p/out.txt"},
		{"redirect glued", `echo x>out.txt`, "/p/out.txt"},
		{"append", `echo x >> log.txt`, "/p/log.txt"},
		{"clobber", `echo x >| out.txt`, "/p/out.txt"},
		{"both streams", `make &> build.log`, "/p/build.log"},
		{"both streams append", `make &>> build.log`, "/p/build.log"},
		{"both streams old form", `make >& build.log`, "/p/build.log"},
		{"stdout by number", `make 1> build.log`, "/p/build.log"},
		{"stderr", `make 2> err.log`, ""},
		{"stderr append", `make 2>> err.log`, ""},
		{"stderr to stdout", `make > all.log 2>&1`, "/p/all.log"},
		{"descriptor", `echo x >&2`, ""},
		{"read", `wc -l < in.txt`, ""},
		{"device", `make > /dev/null`, ""},
		{"quoted operator", `echo "a > b.txt"`, ""},
		{"commit message", `git commit -m "move a > b.txt"`, ""},
		{"commit message by heredoc", "git commit -m \"$(cat <<'EOF'\nfix: x > y.txt\nEOF\n)\"", ""},
		{"quoted target", `echo x > "my file.txt"`, "/p/my file.txt"},
		{"redirect without a command", `> empty.txt`, "/p/empty.txt"},
		{"redirect of a group", `(echo a; echo b) > out.txt`, "/p/out.txt"},
		{"heredoc to a file", "cat > f.go <<'EOF'\nx > y.go\nEOF", "/p/f.go"},
		{"heredoc then file", "cat <<EOF > f.go\nbody\nEOF", "/p/f.go"},
		{"comment", `ls # > no.txt`, ""},
		{"variable target", `echo x > "$OUT"`, ""},
		{"substitution target", `echo x > out-$(date).txt`, ""},
		{"folder target", `echo x > dir`, ""},
		// tee, sed, perl, gofmt.
		{"tee", `ls | tee a.txt b.txt`, "/p/a.txt /p/b.txt"},
		{"tee append", `ls | tee -a a.txt`, "/p/a.txt"},
		{"tee reading", `ls | tee`, ""},
		{"wrapper", `ls | sudo tee /p/a.txt`, "/p/a.txt"},
		{"sed in place bsd", `sed -i '' 's/a/b/' x.go y.go`, "/p/x.go /p/y.go"},
		{"sed in place gnu", `sed -i 's/a/b/' x.go`, "/p/x.go"},
		{"sed suffix", `sed -i.bak 's/a/b/' x.go`, "/p/x.go"},
		{"sed suffix apart", `sed -i .bak 's/a/b/' x.go`, "/p/x.go"},
		{"sed long", `sed --in-place -e 's/a/b/' x.go`, "/p/x.go"},
		{"sed cluster", `sed -E -i '' -e 's/a/b/' -e 's/c/d/' x.go`, "/p/x.go"},
		{"sed reading", `sed -n '1,5p' x.go`, ""},
		{"sed program only reads", `sed -e 's/i/b/' x.go`, ""},
		{"perl in place", `perl -pi -e 's/a/b/' x.go`, "/p/x.go"},
		{"perl in place apart", `perl -i -pe 's/a/b/' x.go y.go`, "/p/x.go /p/y.go"},
		{"perl suffix", `perl -pi.bak -e 's/a/b/' x.go`, "/p/x.go"},
		{"perl reading", `perl -ne 'print if /i/' x.go`, ""},
		{"gofmt write", `gofmt -w x.go y.go`, "/p/x.go /p/y.go"},
		{"gofmt list", `gofmt -l x.go`, ""},
		{"gofmt folder", `gofmt -w dir`, ""},
		// cp, mv, git mv.
		{"cp", `cp a.go b.go`, "/p/b.go"},
		{"cp into folder", `cp -r x.go y.go dir`, "/p/dir/x.go /p/dir/y.go"},
		{"cp into folder with slash", `cp a.go new/`, "/p/new/a.go"},
		{"cp target option", `cp -t dir x.go`, "/p/dir/x.go"},
		{"mv", `mv old.go new.go`, "/p/new.go"},
		{"git mv", `git mv old.go new.go`, "/p/new.go"},
		{"git mv elsewhere", `git -C /q mv old.go new.go`, "/q/new.go"},
		{"git log", `git log -- old.go`, ""},
		{"only reads", `cat a.go && ls dir && grep -n x b.go`, ""},
		// The folder of -t, however it is spelled; find -exec; arithmetic and tests.
		{"cp target cluster", `cp -rt dir x.go`, "/p/dir/x.go"},
		{"cp target cluster slash", `cp -vt new/ x.go`, "/p/new/x.go"},
		{"cp target attached", `cp -tdir x.go`, "/p/dir/x.go"},
		{"cp target long apart", `cp --target-directory dir x.go`, "/p/dir/x.go"},
		{"find exec plus", `find . -exec sed -i s/a/b/ {} +`, ""},
		{"find exec one file", `find . -exec sed -i s/a/b/ x.go \;`, "/p/x.go"},
		{"find exec wrapper", `find . -exec sudo tee x.go \;`, "/p/x.go"},
		{"arithmetic", `(( n > 0 )) && echo > f.txt`, "/p/f.txt"},
		{"arithmetic loop", `for ((i=0; i>5; i++)); do :; done`, ""},
		{"test comparison", `[[ $x > 5 ]] && echo`, ""},
		{"test comparison joined", `if [[ -n $x && $x > 5 ]]; then echo > f.txt; fi`, "/p/f.txt"},
		{"not a test", `echo [[ > f.txt`, "/p/f.txt"},
		{"nested subshells", `((cd a && echo > f.txt) ; true)`, "/p/a/f.txt"},
		{"xargs reading", `xargs -0 grep -l cp a.go b.go`, ""},
		{"wrapper long option", `uv run --with x python3 -c "open('u.py','w')"`, "/p/u.py"},
		{"sudo long option", `sudo --user root tee f.txt`, "/p/f.txt"},
		{"long option attached", `sudo --user=root tee f.txt`, "/p/f.txt"},
		{"long option with no value", `sudo --preserve-env tee f.txt`, "/p/f.txt"},
		{"long option value is a program", `sudo --user tee cat f.txt`, ""},
		{"xargs valued option", `ls | xargs -I{} cp {} dir`, ""},
		{"wrapper valued option", `sudo -u root tee x.go`, "/p/x.go"},
		{"sed long program", `sed --in-place --expression=s/a/b/ x.go`, "/p/x.go"},
		{"node -pe", `node -pe 'require("fs").writeFileSync("a.js", "x")'`, "/p/a.js"},
		{"piped heredoc", "cat <<'EOF' | python3\nopen('a.go','w')\nEOF", "/p/a.go"},
		{"piped heredoc to a file run", "cat <<'EOF' | python3 gen.py\nopen('a.go','w')\nEOF", ""},
		{"heredoc not piped on", "cat <<'EOF' || python3\nopen('a.go','w')\nEOF", ""},
		{"heredoc filtered", "grep x <<'EOF' | python3\nopen('a.go','w')\nEOF", ""},
		// python and node.
		{"python heredoc", "python3 - <<'EOF'\nopen('a.go', 'w').write('x')\nEOF", "/p/a.go"},
		{"python heredoc no dash", "python3 <<EOF\nfrom pathlib import Path\nPath(\"a/b.md\").write_text(\"x\")\nEOF", "/p/a/b.md"},
		{"python -c", `python3 -c 'open("a.go","a").close()'`, "/p/a.go"},
		{"python mode keyword", `python -c 'open("a.go", mode="wb")'`, "/p/a.go"},
		{"python nested call", `python3 -c 'open(os.path.join(r, "a.go"), "w")'`, "/p/a.go"},
		{"python reads", `python3 -c 'print(open("a.go").read())'`, ""},
		{"python read mode", `python3 -c 'open("a.go", "r")'`, ""},
		{"python bare name there", `python3 -c 'open("Makefile","a")'`, "/p/Makefile"},
		{"python running a file", "python3 gen.py <<EOF\nopen('a.go','w')\nEOF", ""},
		{"python module", `python3 -m json.tool a.json`, ""},
		{"python by a runner", `uv run python -c 'open("a.go","w")'`, "/p/a.go"},
		{"node -e", `node -e 'require("fs").writeFileSync("a.js", "x")'`, "/p/a.js"},
		{"node heredoc", "node <<EOF\nfs.writeFileSync(`t`, 'x'); const p = 'a/b.js'\nEOF", "/p/a/b.js"},
		{"node reads", `node -e 'require("fs").readFileSync("a.js")'`, ""},
		{"not a script", `echo 'open("a.go","w")'`, ""},
		// Where the relative path counts.
		{"cd", `cd a && echo > f.txt`, "/p/a/f.txt"},
		{"cd chain", `cd a; cd ../b && echo > f.txt`, "/p/b/f.txt"},
		{"cd after", `echo > f.txt && cd a`, "/p/f.txt"},
		{"cd quoted", `cd "/q" && echo > f.txt`, "/q/f.txt"},
		{"cd home", `cd ~/w && echo > f.txt`, "/home/u/w/f.txt"},
		{"bare cd", `cd && echo > f.txt`, "/home/u/f.txt"},
		{"home target", `echo > ~/f.txt`, "/home/u/f.txt"},
		{"subshell", `(cd a && echo > f.txt); echo > g.txt`, "/p/a/f.txt /p/g.txt"},
		{"substitution", `echo $(cd a; ls) > g.txt`, "/p/g.txt"},
		{"braces keep it", `{ cd a; }; echo > f.txt`, "/p/a/f.txt"},
		{"unreadable cd", `cd "$DIR" && echo > f.txt`, ""},
		{"unreadable cd, absolute path", `cd $(mktemp -d) && echo > /p/f.txt`, "/p/f.txt"},
		{"absolute cd after unreadable", `cd - && cd /q && echo > f.txt`, "/q/f.txt"},
		{"pushd popd", `pushd a && popd && echo > f.txt`, ""},
		// Shells.
		{"sh -c", `cd a && sh -c 'echo > f.txt'`, "/p/a/f.txt"},
		{"shell heredoc", "bash <<EOF\ncd a\necho > f.txt\nEOF\necho > g.txt", "/p/a/f.txt /p/g.txt"},
		{"remote shell", "ssh host <<EOF\necho > f.txt\nEOF", ""},
		{"remote command", `ssh host 'echo > f.txt'`, ""},
		{"repeats", `echo > f.txt; echo >> ./f.txt`, "/p/f.txt"},
		{"nothing", ``, ""},
	}
	for _, c := range cases {
		got := WrittenPaths(context.Background(), c.command, "/p", "/home/u", writtenTree)
		var want []string
		if c.want != "" {
			want = strings.Fields(c.want)
		}
		if c.name == "quoted target" {
			want = []string{c.want}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q writes %q, want %q", c.name, c.command, got, want)
		}
	}
}
