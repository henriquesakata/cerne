package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0832 crit. 4
func TestBoardLink(t *testing.T) {
	const doc = "content/features/F-0001/spec.md"
	for _, c := range []struct{ backend, branch, forge, link string }{
		{"git@github.com:acme/docs.git", "", "", "https://github.com/acme/docs/blob/main/" + doc},
		{"https://tok:s3cret@github.com/acme/docs.git", "", "", "https://github.com/acme/docs/blob/main/" + doc},
		{"https://user:p@ss@github.com/acme/docs", "", "", "https://github.com/acme/docs/blob/main/" + doc},
		{"ssh://git@gitlab.example.com:2222/team/sub/docs.git", "", "", "https://gitlab.example.com/team/sub/docs/-/blob/main/" + doc},
		{"https://git.example.com:3000/acme/docs.git", "", "gitea", "https://git.example.com:3000/acme/docs/src/branch/main/" + doc},
		{"http://tok@git.example.com/acme/docs", "", "gitea", "http://git.example.com/acme/docs/src/branch/main/" + doc},
		{"git@git.example.com:acme/docs.git", "feat/a #1", "gitea", "https://git.example.com/acme/docs/src/branch/feat/a%20%231/" + doc},
		{"git.example.com:acme/docs", "", "gitea", "https://git.example.com/acme/docs/src/branch/main/" + doc},
		// The hosts that take ssh on port 443 are not the web's.
		{"ssh://git@ssh.github.com:443/acme/docs.git", "", "", "https://github.com/acme/docs/blob/main/" + doc},
		{"ssh://git@altssh.gitlab.com:443/acme/docs.git", "", "", "https://gitlab.com/acme/docs/-/blob/main/" + doc},
		// No link: an unknown host, a local path, an address that may still hold a credential.
		{"git@git.example.com:acme/docs.git", "", "", ""},
		{"https://git.example.com/acme/docs", "", "github", ""},
		{"/srv/git/docs.git", "", "gitea", ""},
		{"../docs.git", "", "gitea", ""},
		{"file:///srv/git/docs.git", "", "gitea", ""},
		{`C:\git\docs`, "", "gitea", ""},
		{"https://user:12#secret@github.com/acme/docs", "", "", ""},
		{"https://user:12/secret@github.com/acme/docs", "", "", ""},
		{"user:pa@secret@github.com:acme/docs", "", "", ""},
		{"https://github.com", "", "", ""},
		{"", "", "", ""},
	} {
		var cfg project.Config
		cfg.Backend, cfg.Git.BackendBranch, cfg.Delivery.Forge = c.backend, c.branch, c.forge
		link, _ := boardLink(cfg, doc)
		if link != c.link {
			t.Errorf("boardLink(%q, %q, %q) = %q, want %q", c.backend, c.branch, c.forge, link, c.link)
		}
		if strings.Contains(link, "s3cret") || strings.Contains(link, "secret") || strings.Contains(link, "@") {
			t.Errorf("credential in %q", link)
		}
	}
}

// F-0832 crit. 4: with no link, the agent sends the text; an unknown host
// names the setting that tells cerne it is a Gitea.
func TestBoardDocFallbacks(t *testing.T) {
	for _, c := range []struct {
		backend    string
		wantsForge bool
	}{{"git@git.example.com:acme/docs.git", true}, {"https://tok:s3cret@git.example.com/acme/docs", true}, {"/srv/docs.git", false}} {
		var cfg project.Config
		cfg.Backend = c.backend
		got := boardDocLine(cfg, "F-0001", "spec")
		if !strings.Contains(got, "`cerne show F-0001 --doc spec`") || strings.Contains(got, "delivery.forge") != c.wantsForge || strings.Contains(got, "s3cret") {
			t.Errorf("%s: %q", c.backend, got)
		}
	}
}
