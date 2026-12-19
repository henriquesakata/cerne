package doccheck

import (
	"path"
	"regexp"
	"strings"
)

// backtickRe is an inline code span: where a spec, plan or result cites a path.
var backtickRe = regexp.MustCompile("`([^`\\s]+)`")

// lineSuffixRe is a ":12" or ":12-30" after a cited path.
var lineSuffixRe = regexp.MustCompile(`:\d+(-\d+)?$`)

// CitedPath is one cited file and the ":12" or ":12-30" that followed it.
type CitedPath struct{ Path, Line string }

// CitedPathLines reads the files cited in code spans of text, line suffix
// kept (F-0619): a span with a directory and an extension — a folder, or a
// branch like origin/main, would match every note citing anything under it —
// without a scheme, a glob or a placeholder. Each citation is listed. The
// index (F-0672) and the task package read paths through it.
func CitedPathLines(text string) []CitedPath {
	var out []CitedPath
	for _, m := range backtickRe.FindAllStringSubmatch(text, -1) {
		raw := strings.TrimPrefix(m[1], "./")
		line := strings.TrimPrefix(lineSuffixRe.FindString(raw), ":")
		p := strings.TrimSuffix(lineSuffixRe.ReplaceAllString(raw, ""), "/")
		if !strings.Contains(p, "/") || path.Ext(p) == "" || strings.Contains(p, "://") || strings.ContainsAny(p, "*<>{}$") {
			continue
		}
		out = append(out, CitedPath{p, line})
	}
	return out
}
