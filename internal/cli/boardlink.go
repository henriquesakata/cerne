package cli

import (
	"net"
	"net/url"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/project"
)

// The link to a card's document on the backend's forge (F-0832), for a reader
// who has no checkout: the phone.

// boardDocLine is the link to the doc of card id, or how the agent sends its
// text when there is no link to build.
func boardDocLine(cfg project.Config, id, doc string) string {
	link, unknownHost := boardLink(cfg, "content/features/"+id+"/"+doc+".md")
	if link != "" {
		return "read the " + doc + ": " + link
	}
	line := "read the " + doc + ": there is no link, so the agent sends its text in this chat: `cerne show " + id + " --doc " + doc + "`"
	if unknownHost != "" {
		line += " (host " + unknownHost + " is unknown: if it is a Gitea, set delivery.forge to \"gitea\" to get links)"
	}
	return line
}

// boardLink is the address of rel, a file of the backend's branch, on its
// forge, with no credential in it; "" for a local backend, for an address that
// may still hold a credential after redacting and for a host cerne does not
// know, which it then returns.
func boardLink(cfg project.Config, rel string) (link, unknownHost string) {
	u := gitaddr.FileURLToPath(strings.TrimSpace(cfg.Backend))
	// "?" and "#" cut an address early, and what is before may be the password.
	if u == "" || gitaddr.IsLocal(u) || strings.ContainsAny(u, "?#") {
		return "", ""
	}
	scheme, hostPath, ok := gitaddr.HostPath(gitaddr.Redact(u))
	host, repo, _ := strings.Cut(hostPath, "/")
	if !ok || host == "" || repo == "" || strings.Contains(hostPath, "@") {
		return "", ""
	}
	if scheme != "http" {
		if h, _, err := net.SplitHostPort(host); err == nil && scheme != "https" {
			host = h // the port of ssh is not the web's
		}
		scheme = "https"
		switch host { // where the two forges take ssh on port 443
		case "ssh.github.com":
			host = "github.com"
		case "altssh.gitlab.com":
			host = "gitlab.com"
		}
	}
	var blob string
	switch {
	case strings.Contains(host, "gitlab"):
		blob = "/-/blob/"
	case strings.Contains(host, "github"):
		blob = "/blob/"
	case cfg.Delivery.Forge == "gitea":
		blob = "/src/branch/"
	default:
		return "", host
	}
	return (&url.URL{Scheme: scheme, Host: host, Path: "/" + repo + blob + cfg.Git.Branch() + "/" + rel}).String(), ""
}
