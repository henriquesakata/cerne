// Package gitaddr reads the spellings of a git backend address (F-0763): the
// one normalization the origin guard of the cache (internal/gitback) and the
// linked bases (internal/project, internal/app) share. No network.
package gitaddr

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	winDrive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	// scpUser is "git@host:path"; bare is the user-less "host:path", which git
	// accepts too.
	scpUser = regexp.MustCompile(`^[a-zA-Z0-9_.-]+@[^/]+:`)
	bare    = regexp.MustCompile(`^[A-Za-z0-9_.-]+:`)

	defaultPorts = map[string]string{"ssh": "22", "https": "443", "http": "80"}
)

// IsLocal reports whether u is a filesystem path, a Windows drive path
// included (the scp form would otherwise take it for the host "C").
func IsLocal(u string) bool {
	return winDrive.MatchString(u) || (!strings.Contains(u, "://") && !scpUser.MatchString(u) && !bare.MatchString(u))
}

// FileURLToPath turns file:///x, file://localhost/x and file:///C:/x into a
// path; anything else is returned as it is.
func FileURLToPath(u string) string {
	rest, ok := strings.CutPrefix(u, "file://")
	if !ok {
		return u
	}
	rest = strings.TrimPrefix(rest, "localhost")
	if p, err := url.PathUnescape(rest); err == nil {
		rest = p
	}
	if len(rest) > 2 && rest[0] == '/' && winDrive.MatchString(rest[1:]) {
		rest = rest[1:]
	}
	return rest
}

// ExpandLocal makes a local path absolute: ~ is the home, a relative path
// starts at the process cwd.
func ExpandLocal(u string) string {
	if rest, ok := strings.CutPrefix(u, "~"); ok && (rest == "" || rest[0] == '/') {
		if home, err := os.UserHomeDir(); err == nil {
			u = home + rest
		}
	}
	if abs, err := filepath.Abs(u); err == nil {
		u = abs
	}
	return u
}

// HostPath splits a remote into its scheme (the scp form is ssh) and
// host[:port]/path: no user or password, no default port, no trailing slash or
// ".git", the host in lower case (the path's case is kept). ok is false for a
// URL that does not parse.
func HostPath(u string) (scheme, hostPath string, ok bool) {
	scheme, host, port, path := "ssh", "", "", ""
	if s, rest, found := strings.Cut(u, "://"); found {
		pu, err := url.Parse(s + "://" + rest)
		if err != nil {
			return "", "", false
		}
		scheme, host, port, path = pu.Scheme, pu.Hostname(), pu.Port(), pu.Path
	} else {
		rest := u[strings.Index(u, "@")+1:] // -1+1 = 0 when there is no user
		host, path, _ = strings.Cut(rest, ":")
	}
	if port == defaultPorts[scheme] {
		port = ""
	}
	if port != "" {
		port = ":" + port
	}
	path = "/" + strings.TrimLeft(strings.TrimSuffix(strings.TrimRight(path, "/"), ".git"), "/")
	return scheme, strings.ToLower(host) + port + path, true
}

// CarriesSecret reports an address whose userinfo must not be written down or
// reach a process argument list: a password anywhere, or any userinfo over
// http (a token is often the user name).
func CarriesSecret(u string) bool {
	if parsed, err := url.Parse(u); err == nil && parsed.User != nil {
		_, password := parsed.User.Password()
		return password || parsed.Scheme == "http" || parsed.Scheme == "https"
	}
	if strings.Contains(u, "://") {
		return false
	}
	at := strings.Index(u, "@")
	return at > 0 && !strings.Contains(u[:at], "/") && strings.Contains(u[:at], ":")
}

// Normalize is the identity of a backend, whatever its spelling: a remote is
// host[:port]/path without scheme or user; a local folder is its absolute path
// with links resolved, a relative one starting at baseDir (the .cernerc
// folder).
func Normalize(u, baseDir string) string {
	u = FileURLToPath(strings.TrimSpace(u))
	if !IsLocal(u) {
		if _, hp, ok := HostPath(u); ok {
			return hp
		}
		return strings.TrimRight(u, "/")
	}
	return resolveLinks(local(u, baseDir))
}

// resolveLinks resolves the links of the part of p that exists: a folder that
// is away for a while keeps its address.
func resolveLinks(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolveLinks(parent), filepath.Base(p))
}

func local(u, baseDir string) string {
	if !filepath.IsAbs(u) && !strings.HasPrefix(u, "~") && !winDrive.MatchString(u) && baseDir != "" {
		u = filepath.Join(baseDir, u)
	}
	return filepath.Clean(ExpandLocal(u))
}

// Same reports whether a and b name the same backend; two local paths also
// when they are one folder (a case-insensitive volume).
func Same(a, b, baseDir string) bool {
	if Normalize(a, baseDir) == Normalize(b, baseDir) {
		return true
	}
	a, b = FileURLToPath(strings.TrimSpace(a)), FileURLToPath(strings.TrimSpace(b))
	if !IsLocal(a) || !IsLocal(b) {
		return false
	}
	fa, errA := os.Stat(local(a, baseDir))
	fb, errB := os.Stat(local(b, baseDir))
	return errA == nil && errB == nil && os.SameFile(fa, fb)
}
