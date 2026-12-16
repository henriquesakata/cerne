package cost

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Synthetic ids of the fixtures under testdata/copilot: the session folder, a
// subagent's agentId and its native shell id.
const (
	cpFolder = "11111111-1111-4111-8111-111111111111"
	cpAgent  = "22222222-2222-4222-8222-222222222222"
	cpNative = "33333333-3333-4333-8333-333333333333"
)

// copilotHome writes content as <home>/session-state/<folder>/events.jsonl,
// last modified age ago, and returns the root.
func copilotHome(t *testing.T, folder string, content []byte, age time.Duration) string {
	t.Helper()
	root := t.TempDir()
	return addCopilotSession(t, root, folder, content, age)
}

func addCopilotSession(t *testing.T, root, folder string, content []byte, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, "session-state", folder)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(p, content, 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return root
}

func copilotFixture(t *testing.T, version string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "copilot", version, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// F-0628 crit. 2, 3
func TestCopilotLocate(t *testing.T) {
	root := copilotHome(t, cpFolder, copilotFixture(t, "1.0.126-4"), time.Minute)
	for _, tc := range []struct {
		name, id string
		want     CopilotPlace
		ok       bool
	}{
		{"folder", cpFolder, CopilotPlace{Folder: cpFolder, Native: cpFolder}, true},
		{"native by owner or usage record", cpNative, CopilotPlace{Folder: cpFolder, Agent: cpAgent, Native: cpNative}, true},
		{"agent id", cpAgent, CopilotPlace{Folder: cpFolder, Agent: cpAgent, Native: cpAgent}, true},
		{"unknown id", "44444444-4444-4444-8444-444444444444", CopilotPlace{}, false},
		{"empty id", "", CopilotPlace{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := CopilotLocate([]string{root}, tc.id)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("CopilotLocate(%q) = %+v, %v; want %+v, %v", tc.id, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// F-0628 crit. 12
func TestCopilotLocateBounds(t *testing.T) {
	line := func(id string) []byte {
		return []byte(`{"type":"tool.execution_start","agentId":"` + cpAgent + `","data":{"ownerNativeSessionId":"` + id + `"}}` + "\n")
	}
	t.Run("an id never becomes a path", func(t *testing.T) {
		root := t.TempDir()
		addCopilotSession(t, root, "escape", []byte("{}\n"), time.Minute)
		if got, ok := CopilotLocate([]string{filepath.Join(root, "session-state", "escape")}, "../escape"); ok {
			t.Fatalf("found %+v for a path-like id", got)
		}
		if got, ok := CopilotLocate([]string{root}, "../escape"); ok {
			t.Fatalf("found %+v for a path-like id", got)
		}
	})
	t.Run("a match past the 1 MiB tail is not found", func(t *testing.T) {
		content := append(line(cpNative), bytes.Repeat([]byte(`{"type":"x"}`+"\n"), (1<<20)/12+10)...)
		root := copilotHome(t, cpFolder, content, time.Minute)
		if got, ok := CopilotLocate([]string{root}, cpNative); ok {
			t.Fatalf("found %+v beyond the tail", got)
		}
	})
	t.Run("a file older than 12 h is not scanned, its folder is still listed", func(t *testing.T) {
		root := copilotHome(t, cpFolder, line(cpNative), 13*time.Hour)
		if got, ok := CopilotLocate([]string{root}, cpNative); ok {
			t.Fatalf("scanned a 13 h old file: %+v", got)
		}
		if got, ok := CopilotLocate([]string{root}, cpFolder); !ok || got.Folder != cpFolder {
			t.Fatalf("the listing must show a 13 h old folder: %+v, %v", got, ok)
		}
	})
	t.Run("the newest file wins", func(t *testing.T) {
		root := copilotHome(t, "aaaaaaaa-0000-4000-8000-000000000001", line(cpNative), time.Hour)
		addCopilotSession(t, root, "bbbbbbbb-0000-4000-8000-000000000002", line(cpNative), time.Minute)
		got, ok := CopilotLocate([]string{root}, cpNative)
		if !ok || got.Folder != "bbbbbbbb-0000-4000-8000-000000000002" {
			t.Fatalf("got %+v, %v; want the newer folder", got, ok)
		}
	})
	t.Run("nothing is written under the root", func(t *testing.T) {
		root := copilotHome(t, cpFolder, copilotFixture(t, "1.0.126-4"), time.Minute)
		before := copilotTree(t, root)
		CopilotLocate([]string{root}, cpNative)
		CopilotLocate([]string{root}, cpFolder)
		if after := copilotTree(t, root); after != before {
			t.Fatalf("tree changed:\n%s\n--- after\n%s", before, after)
		}
	})
}

// copilotTree lists every path under root with its size and mtime.
func copilotTree(t *testing.T, root string) string {
	t.Helper()
	var b bytes.Buffer
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		info, _ := d.Info()
		b.WriteString(p + " " + info.ModTime().String() + " " + strconv.FormatInt(info.Size(), 10) + "\n")
		return nil
	})
	return b.String()
}

// ev builds one events.jsonl line: agent is the top-level agentId ("" for the
// main thread), data the JSON object of its data.
func cpEv(typ, agent, data string) string {
	if agent != "" {
		agent = `"agentId":"` + agent + `",`
	}
	return `{"type":"` + typ + `",` + agent + `"id":"x","data":` + data + "}\n"
}

// start is a tool.execution_start of cmd by model; owner is the
// ownerNativeSessionId of a subagent's call.
func cpStart(call, cmd, model, owner string) string {
	agent, o := "", ""
	if owner != "" {
		agent, o = cpAgent, `,"ownerNativeSessionId":"`+owner+`"`
	}
	return cpEv("tool.execution_start", agent, `{"toolCallId":"`+call+`","toolName":"bash","arguments":{"command":"`+cmd+`"},"model":"`+model+`"`+o+`}`)
}

func cpDone(call string) string {
	return cpEv("tool.execution_complete", "", `{"toolCallId":"`+call+`","success":true}`)
}

func cpMsg(agent, model string) string {
	return cpEv("assistant.message", agent, `{"model":"`+model+`"}`)
}

var (
	mainPlace = CopilotPlace{Folder: cpFolder, Native: cpFolder}
	subPlace  = CopilotPlace{Folder: cpFolder, Agent: cpAgent, Native: cpNative}
)

// F-0628 crit. 6, 7, 8
func TestCopilotAuthorModel(t *testing.T) {
	note, push, spec := []string{"note", "new", "--title", "t"}, []string{"push"}, []string{"feature", "spec", "F-1"}
	join := func(ss ...string) string { return strings.Join(ss, "") }
	for _, tc := range []struct {
		name  string
		file  string
		place CopilotPlace
		args  []string
		model string
		found bool
	}{
		{"one pending call of the main thread", join(cpStart("c1", "cerne note new --title t", "model-main", "")), mainPlace, note, "model-main", true},
		{"the sub's pending call is not the main thread's", join(cpMsg("", "model-main"), cpStart("c1", "cerne note new", "model-sub", cpNative)), mainPlace, note, "model-main", true},
		{"the main thread's pending call is not the sub's", join(cpMsg(cpAgent, "model-sub"), cpStart("c1", "cerne note new", "model-main", "")), subPlace, note, "model-sub", true},
		{"both pending, each gets its own (main)", join(cpStart("c1", "cerne note new", "model-main", ""), cpStart("c2", "cerne note new", "model-sub", cpNative)), mainPlace, note, "model-main", true},
		{"both pending, each gets its own (sub)", join(cpStart("c1", "cerne note new", "model-main", ""), cpStart("c2", "cerne note new", "model-sub", cpNative)), subPlace, note, "model-sub", true},
		{"two pending calls, two models", join(cpStart("c1", "cerne push", "model-a", ""), cpStart("c2", "cerne push", "model-b", "")), mainPlace, push, "", true},
		{"two pending calls, same model", join(cpStart("c1", "cerne push", "model-a", ""), cpStart("c2", "cerne push", "model-a", "")), mainPlace, push, "model-a", true},
		{"an answered call is not pending", join(cpStart("c1", "cerne push", "model-a", ""), cpDone("c1"), cpStart("c2", "cerne push", "model-b", "")), mainPlace, push, "model-b", true},
		{"no pending call: the last model of the owner", join(cpStart("c1", "cerne push", "model-a", ""), cpDone("c1"), cpMsg("", "model-b")), mainPlace, push, "model-b", true},
		{"no pending call: the sub's last message", join(cpMsg(cpAgent, "model-sub"), cpMsg("", "model-main")), subPlace, push, "model-sub", true},
		{"a different verb does not match", join(cpStart("c1", "cerne push", "model-a", ""), cpStart("c2", "cerne feature spec F-1", "model-b", "")), mainPlace, spec, "model-b", true},
		{"a call of another command does not match", join(cpStart("c1", "git push", "model-a", ""), cpMsg("", "model-b")), mainPlace, push, "model-b", true},
		{"sub falls back to subagent.started", join(cpEv("subagent.started", cpAgent, `{"model":"model-sub"}`), cpMsg("", "model-main")), subPlace, push, "model-sub", true},
		{"main falls back to the last model_change", join(cpEv("session.start", "", `{"selectedModel":"model-s"}`), cpEv("session.model_change", "", `{"newModel":"model-1"}`), cpEv("session.model_change", "", `{"newModel":"model-2"}`)), mainPlace, push, "model-2", true},
		{"main falls back to selectedModel", cpEv("session.start", "", `{"selectedModel":"model-s"}`), mainPlace, push, "model-s", true},
		{"a sub's model_change-less file gives the main nothing", cpEv("subagent.started", cpAgent, `{"model":"model-sub"}`), mainPlace, push, "", false},
		{"no model at all", cpEv("session.info", "", `{}`), mainPlace, push, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := copilotHome(t, cpFolder, []byte(tc.file), time.Minute)
			model, found := CopilotAuthorModel([]string{root}, tc.place, tc.args)
			if model != tc.model || found != tc.found {
				t.Fatalf("got %q, %v; want %q, %v", model, found, tc.model, tc.found)
			}
		})
	}
	t.Run("a folder the listing does not show", func(t *testing.T) {
		root := copilotHome(t, cpFolder, []byte(cpStart("c1", "cerne push", "model-a", "")), time.Minute)
		if m, ok := CopilotAuthorModel([]string{root}, CopilotPlace{Folder: "../" + cpFolder, Native: "x"}, push); m != "" || ok {
			t.Fatalf("got %q, %v", m, ok)
		}
		if m, ok := CopilotAuthorModel([]string{root}, CopilotPlace{Folder: "nope", Native: "nope"}, push); m != "" || ok {
			t.Fatalf("got %q, %v", m, ok)
		}
	})
}

// F-0628 crit. 10
func TestCopilotAuthorModelTolerant(t *testing.T) {
	// What each fixture's session yields; a fixture folder without a row fails.
	type want struct {
		place CopilotPlace
		args  []string
		model string
		found bool
	}
	push, note := []string{"push"}, []string{"note", "new"}
	rows := map[string][]want{
		"1.0.112":   {{mainPlace, push, "model-main", true}, {mainPlace, note, "model-main", true}},
		"1.0.126-4": {{mainPlace, note, "model-main", true}, {subPlace, note, "model-sub", true}, {mainPlace, push, "model-main", true}},
		"1.0.128":   {{mainPlace, push, "model-main", true}, {mainPlace, note, "model-main", true}},
	}
	junk := []string{
		"this is not json",
		`{"type":"weird.future.type","data":{"x":[1,2]}}`,
		`{"type":"assistant.message","data":{"model":42}}`,
		`{"type":"tool.execution_start","data":{"arguments":{"command":"cerne push"}}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"j1","arguments":{"command":"cerne push"}}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"j2","arguments":"cerne push","model":42}}`,
		`{"type":"tool.execution_start","data":{"toolCallId":"j3","arguments":{"command":7},"model":42}}`,
		`{"type":"session.model_change","data":{"newModel":{"id":"x"}}}`,
		`{"type":"session.start"}`,
		`{}`,
		``,
	}
	dirs, err := os.ReadDir(filepath.Join("testdata", "copilot"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		t.Run(d.Name(), func(t *testing.T) {
			ws, ok := rows[d.Name()]
			if !ok {
				t.Fatalf("fixture %s has no expectation", d.Name())
			}
			clean := copilotFixture(t, d.Name())
			var noisy strings.Builder
			for _, line := range strings.Split(strings.TrimRight(string(clean), "\n"), "\n") {
				for _, j := range junk {
					noisy.WriteString(j + "\n")
				}
				noisy.WriteString(line + "\n")
			}
			for _, j := range junk {
				noisy.WriteString(j + "\n")
			}
			for name, file := range map[string][]byte{"clean": clean, "noisy": []byte(noisy.String())} {
				root := copilotHome(t, cpFolder, file, time.Minute)
				for _, w := range ws {
					model, found := CopilotAuthorModel([]string{root}, w.place, w.args)
					if model != w.model || found != w.found {
						t.Errorf("%s %v %v: got %q, %v; want %q, %v", name, w.place.Agent != "", w.args, model, found, w.model, w.found)
					}
				}
			}
		})
	}
}
