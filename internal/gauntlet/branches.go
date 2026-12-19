package gauntlet

import (
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
)

// FeatureBranchFiles maps each of ids to the files its branches change against
// the base (F-0600). A branch is a local or origin ref with commits outside
// the base whose name cites the id (domain.BranchIDs) or that holds a commit
// of the id (ownCommit); its files are `git diff --name-only <base>...<ref>`
// minus the default excludes, summed over the id's branches and sorted. An id
// with no branch is not in the map; one whose branches change only excluded
// files maps to an empty list. Only the refs already in the clone are read:
// no fetch. base is the one resolveBase picks. Only resolveBase and the ref
// listing fail the call: a log git cannot read links by name alone, and a ref
// git cannot diff against the base (no merge base: an orphan branch, a shallow
// clone) is skipped.
func FeatureBranchFiles(dir, pinBranch string, ids []string) (files map[string][]string, base string, err error) {
	branches, base, err := FeatureBranches(dir, pinBranch, ids)
	if err != nil {
		return nil, base, err
	}
	files = map[string][]string{}
	for id, refs := range branches {
		for _, ref := range refs {
			out, err := runGit(dir, append([]string{"diff", "--name-only", "--no-renames", "-z", base + "..." + ref, "--", "."}, excludeArgs(nil)...)...)
			if err != nil {
				continue
			}
			changed := slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" })
			files[id] = append(files[id], changed...)
		}
	}
	for id, fs := range files {
		slices.Sort(fs)
		files[id] = slices.Compact(fs)
	}
	return files, base, nil
}

// FeatureBranches maps each of ids to the refs that are its branches (F-0658):
// local or origin refs with commits outside the base, by the rules of
// FeatureBranchFiles, sorted by name. An id with no branch is not in the map.
func FeatureBranches(dir, pinBranch string, ids []string) (branches map[string][]string, base string, err error) {
	base, err = resolveBase(dir, "", pinBranch)
	if err != nil {
		return nil, "", err
	}
	out, err := runGit(dir, "for-each-ref", "--format=%(refname:short)", "--no-merged="+base, "refs/heads", "refs/remotes/origin")
	if err != nil {
		return nil, base, err
	}
	refs := slices.DeleteFunc(strings.Fields(out), func(r string) bool { return r == "origin" || r == "origin/HEAD" })
	if len(refs) == 0 {
		return map[string][]string{}, base, nil
	}
	slices.Sort(refs)
	owners := map[string][]string{} // ref → the ids it is a branch of
	link := func(ref, id string) {
		if !slices.Contains(owners[ref], id) {
			owners[ref] = append(owners[ref], id)
		}
	}
	for _, r := range refs {
		for _, id := range domain.BranchIDs(r) {
			if slices.Contains(ids, id) {
				link(r, id)
			}
		}
	}
	// One log for every ref: --source names the ref each commit was reached by.
	// ponytail: a commit reachable from two refs names only one of them, so a
	// branch stacked on another's may take its commits; the warning errs wide.
	log, _ := runGit(dir, append(append([]string{"log", "--no-merges", "--source", "--format=%S%x00%s%x00%B%x1e"}, refs...), "--not", base)...)
	for _, rec := range strings.Split(log, "\x1e") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x00", 3)
		if len(f) < 3 {
			continue
		}
		for _, id := range ids {
			if own, _ := ownCommit(f[1], f[2], id); own {
				link(f[0], id)
			}
		}
	}
	branches = map[string][]string{}
	for _, ref := range refs {
		for _, id := range owners[ref] {
			branches[id] = append(branches[id], ref)
		}
	}
	return branches, base, nil
}
