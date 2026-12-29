package domain

import (
	"slices"
	"testing"
)

// F-0791 crit. 1, 2, 3, 4
func TestOriginIDs(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"own ids, in and out of [[ ]]", "See N-0006, [[F-0009]], [[D-0001|why]] and _RB-0001_.", "See origin:N-0006, [[origin:F-0009]], [[origin:D-0001|why]] and _origin:RB-0001_."},
		{"a list", "F-0001/F-0002, F-0001..F-0005", "origin:F-0001/origin:F-0002, origin:F-0001..origin:F-0005"},
		{"the destination base", "plat:N-0136 and [[plat:N-0137]]", "N-0136 and [[N-0137]]"},
		{"another linked base", "outra:N-0001", "origin:outra:N-0001"},
		{"already from an origin", "origin:N-0001, plat:origin:N-0002 and outra:origin:N-0003", "origin:origin:N-0001, plat:origin:N-0002 and origin:outra:origin:N-0003"},
		{"a slash or a dot that names no file", "F-0001/v0.49 F-0002.Next F-0003/e.g. this", "origin:F-0001/v0.49 origin:F-0002.Next origin:F-0003/e.g. this"},
		{"link targets", "[a](<N-0001>) [a](#F-0001) [a](docs?ref=F-0001) [a](x \"N-0002\")\n[a]: F-0001\n  [b]: <docs?ref=F-0002> \"t\"", "[a](<N-0001>) [a](#F-0001) [a](docs?ref=F-0001) [a](x \"origin:N-0002\")\n[a]: F-0001\n  [b]: <docs?ref=F-0002> \"t\""},
		{"no reference definition", "[note]: F-0001 broke\n[^1]: F-0002\n[[F-0003]]: why", "[note]: origin:F-0001 broke\n[^1]: origin:F-0002\n[[origin:F-0003]]: why"},
		{"a word that is no base name", "card:F-0012 cerne:N-0001", "card:origin:F-0012 cerne:origin:N-0001"},
		{"addresses, paths and files", "https://x.test/N-0001 assets/N-0001.png ![N-0002](N-0003.png) [a](N-0004) N-0005/spec.md F-0006-notes.md", "https://x.test/N-0001 assets/N-0001.png ![origin:N-0002](N-0003.png) [a](N-0004) N-0005/spec.md F-0006-notes.md"},
		{"end of a sentence", "Read N-0001.", "Read origin:N-0001."},
		{"no id", "nothing here", "nothing here"},
	} {
		if got, _ := OriginIDs("plat", c.in); got != c.want {
			t.Errorf("%s: %q\n got %q\nwant %q", c.name, c.in, got, c.want)
		}
	}
}

// F-0791 crit. 6
func TestOriginIDsSaysWhichItMarked(t *testing.T) {
	_, got := OriginIDs("plat", "N-0006, plat:N-0001, outra:N-0002, n-0006, origin:N-0009, N-0003.png")
	if want := []string{"N-0006", "outra:N-0002", "origin:N-0009"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
