package cost

import (
	"reflect"
	"strings"
	"testing"
)

// F-0748 crit. 3: the commands and edited files of each card, from the main and
// subagent transcripts of its sessions, by the binding in force at the line; a
// card with no tool call read has no entry.
func TestCardActions(t *testing.T) {
	in := fixture(t)
	root := in.Roots[0]
	for _, id := range []string{"F-0001", "F-0002", "F-0003"} {
		saveFeature(t, in.RepoDir, id, "implemented")
	}
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	bindAt(t, in.CacheDir, "s", "", "F-0002", at(5))
	line := func(ts int, name, input string) string {
		return `{"type":"assistant","timestamp":"` + at(ts).Format("2006-01-02T15:04:05Z07:00") + `","cwd":"/w","message":{"content":[{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
	}
	writeLines(t, root, "-p/s.jsonl",
		line(2, "Bash", `{"command":"git tag"}`),
		line(3, "Read", `{"file_path":"/w/r.go"}`),
		line(6, "Edit", `{"file_path":"/w/a.go"}`),
		`{"type":"user","message":{"content":"Bash tool_use"}}`)
	writeLines(t, root, "-p/s/subagents/agent-1.jsonl", line(3, "Write", `{"file_path":"/w/b.go"}`))
	bindAt(t, in.CacheDir, "s", "2", "F-0002", at(2)) // a subagent on another card than its session
	writeLines(t, root, "-p/s/subagents/agent-2.jsonl", strings.Replace(line(4, "Bash", `{"command":"ls"}`), "{", `{"agentId":"2",`, 1))
	got, err := CardActions(in.CacheDir, in.RepoDir, in.Roots, []string{"F-0001", "F-0002", "F-0003"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Actions{
		"F-0001": {Commands: []string{"git tag"}, Edits: []Edit{{"/w/b.go", "/w"}}},
		"F-0002": {Commands: []string{"ls"}, Edits: []Edit{{"/w/a.go", "/w"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

// The files a command writes count with the edited ones, read as the hook reads
// them, so the past cards a condition would have fired in include them.
//
// F-0823 crit. 12
func TestCardActionsHaveTheShellWrites(t *testing.T) {
	in := fixture(t)
	saveFeature(t, in.RepoDir, "F-0001", "implemented")
	bindAt(t, in.CacheDir, "s", "", "F-0001", at(1))
	writeLines(t, in.Roots[0], "-p/s.jsonl", `{"type":"assistant","timestamp":"`+at(2).Format("2006-01-02T15:04:05Z07:00")+
		`","cwd":"/w","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"cd pkg && sed -i 's/a/b/' a.go && cat b.go"}}]}}`)
	got, err := CardActions(in.CacheDir, in.RepoDir, in.Roots, []string{"F-0001"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Edit{{"/w/pkg/a.go", "/w"}}; !reflect.DeepEqual(got["F-0001"].Edits, want) {
		t.Fatalf("edits %+v", got["F-0001"].Edits)
	}
}
