package app

import (
	"slices"
	"strings"
)

// draftBaseKey is the frontmatter line 'cerne show --doc' adds (F-0714): the
// version of the document a draft started from. It is never stored.
const draftBaseKey = "cerne_base"

// AddDraftBase returns body with one cerne_base line, right after the cerne_id
// of the block that opens it: the first 12 characters of the ContentHash of
// stored, the file's bytes. A body with no such block comes back as is.
func AddDraftBase(body string, stored []byte) string {
	lines := strings.Split(body, "\n")
	start, end := openingBlock(lines)
	for i := start + 1; i < end; i++ {
		if isKey(lines[i], "cerne_id") {
			line := draftBaseKey + ": " + ContentHash(stored)[:12]
			if strings.HasSuffix(lines[i], "\r") {
				line += "\r"
			}
			lines = slices.Insert(lines, i+1, line)
			return stripDraftBaseExcept(lines, i+1)
		}
	}
	return body
}

// StripDraftBase drops the cerne_base lines of the block that opens content.
func StripDraftBase(content string) string {
	return stripDraftBaseExcept(strings.Split(content, "\n"), -1)
}

func stripDraftBaseExcept(lines []string, keep int) string {
	start, end := openingBlock(lines)
	out := lines[:0:0]
	for i, l := range lines {
		if i != keep && i > start && i < end && isKey(l, draftBaseKey) {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func isKey(line, key string) bool {
	k, _, ok := strings.Cut(line, ":")
	return ok && k == key
}

// openingBlock is the line range of the frontmatter block that opens lines,
// after blank lines and a BOM: the two '---' lines. start == end when there is
// none.
func openingBlock(lines []string) (start, end int) {
	for i, l := range lines {
		t := strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if t == "" {
			continue
		}
		if t != "---" {
			break
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				return i, j
			}
		}
		break
	}
	return 0, 0
}
