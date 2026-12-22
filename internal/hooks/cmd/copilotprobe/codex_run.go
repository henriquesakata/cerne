package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The driver of the `codex` verb: builds the probe project, asks Codex what it
// loaded (app-server hooks/list and skills/list, no turn), runs one scripted
// turn on the surface and measures the session rollout it leaves.

type codexOpts struct {
	surface, dir, repo, cerne, date string
	live, keep                      bool
}

const turnTimeout = 3 * time.Minute

type codexProbe struct {
	dir, proj, home, codexHome string
	cerneBin, codexBin         string
	env                        []string
}

func (p *codexProbe) command(ctx context.Context, cwd, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir, c.Env = cwd, p.env
	return c
}

// sh runs a command of the probe's closed environment and returns its output.
func (p *codexProbe) sh(ctx context.Context, cwd, name string, args ...string) (string, error) {
	out, err := p.command(ctx, cwd, name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", filepath.Base(name), strings.Join(args, " "), err, tail(string(out)))
	}
	return string(out), nil
}

func tail(s string) string {
	if len(s) > 600 {
		return "…" + s[len(s)-600:]
	}
	return s
}

var versionLine = regexp.MustCompile(`\d+\.\d+\.\d+[0-9A-Za-z.+-]*`)

func cmdCodex(stdout io.Writer, o codexOpts) error {
	switch o.surface {
	case "cli", "exec", "app-server":
	default:
		return fmt.Errorf("unknown surface %q (cli, exec or app-server)", o.surface)
	}
	if o.surface != "cli" && o.dir == "" {
		return errors.New("--dir is required for exec and app-server")
	}
	if o.cerne == "" {
		return errors.New("--cerne <binary> is required")
	}
	if o.date == "" {
		o.date = time.Now().UTC().Format("2006-01-02")
	}
	repo, err := filepath.Abs(o.repo)
	if err != nil {
		return err
	}
	codexBin, err := exec.LookPath("codex")
	if err != nil {
		return errors.New("codex is not on the PATH")
	}
	cerneBin, err := filepath.Abs(o.cerne)
	if err != nil {
		return err
	}
	ctx := context.Background()
	// Version strings come from the binaries, run with a closed environment too.
	bare := &codexProbe{env: []string{"PATH=" + filepath.Dir(codexBin) + ":/usr/bin:/bin", "HOME=" + os.TempDir(), "TERM=dumb"}}
	vout, err := bare.sh(ctx, os.TempDir(), codexBin, "--version")
	if err != nil {
		return err
	}
	version := versionLine.FindString(vout)
	cout, err := bare.sh(ctx, os.TempDir(), cerneBin, "--version")
	if err != nil {
		return err
	}
	cerneVersion := strings.TrimSpace(strings.TrimPrefix(strings.SplitN(cout, "\n", 2)[0], "cerne "))
	if version == "" {
		return fmt.Errorf("no version in %q", vout)
	}
	fmt.Fprintf(stdout, "%s %s\n", o.surface, version)

	plan := codexPlan
	if o.live {
		plan = "live model"
	}
	realHome, _ := os.UserHomeDir()
	var obs codexObs
	var norm *normalizer
	if o.surface == "cli" {
		norm = newNormalizer(filepath.Join(os.TempDir(), "unused"), realHome)
	} else {
		dir, err := filepath.Abs(o.dir)
		if err != nil {
			return err
		}
		if err := prepareCodexDir(dir); err != nil {
			return err
		}
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			dir = r
		}
		if !o.keep {
			defer os.RemoveAll(dir)
		}
		p := &codexProbe{dir: dir, home: filepath.Join(dir, "home"), codexHome: filepath.Join(dir, "home", ".codex"), cerneBin: cerneBin, codexBin: codexBin}
		p.proj = filepath.Join(p.home, "probe", "taskflow")
		p.env = codexChildEnv(dir, cerneBin, codexBin)
		nonce, err := p.setup(ctx)
		if err != nil {
			return err
		}
		if obs, err = p.observe(ctx, o, nonce); err != nil {
			return err
		}
		norm = newNormalizer(dir, realHome)
	}
	cells, err := writeCodexRun(repo, o.surface, version, o.date, cerneVersion, plan, obs, norm)
	if err != nil {
		return err
	}
	failed := 0
	for _, k := range codexCapabilities() {
		c := cells[k]
		if c.State != "verified" {
			fmt.Fprintf(stdout, "%-9s %s: %s\n", c.State, k, c.Note)
		}
		if c.State == "failed" {
			failed++
		}
	}
	fmt.Fprintf(stdout, "%d cells, %d verified, %d failed; fixtures in %s/%s-%s\n", len(cells), countState(cells, "verified"), failed, codexFixturesRel, o.surface, safeName(version))
	if failed > 0 {
		return fmt.Errorf("%d cell(s) failed on %s", failed, o.surface)
	}
	return nil
}

// setup builds the probe project inside the fake HOME: the cerne demo, the
// edit gate on, the Codex hooks and skill, one note whose title holds a nonce.
func (p *codexProbe) setup(ctx context.Context) (nonce string, err error) {
	if _, err = p.sh(ctx, p.home, p.cerneBin, "demo", filepath.Join(p.home, "probe")); err != nil {
		return "", err
	}
	rc := filepath.Join(p.proj, ".cernerc")
	raw, err := os.ReadFile(rc)
	if err != nil {
		return "", err
	}
	pid := "taskflow-probe-codex-" + randHex()
	s := regexp.MustCompile(`(?m)^project_id = .*$`).ReplaceAllString(string(raw), `project_id = "`+pid+`"`)
	if strings.Contains(s, "[gates]") {
		s = strings.Replace(s, "[gates]", "[gates]\n  work_gate = \"on\"", 1)
	} else {
		s += "\n[gates]\n  work_gate = \"on\"\n"
	}
	if err = os.WriteFile(rc, []byte(s), 0o644); err != nil {
		return "", err
	}
	for _, a := range [][]string{
		{"hook", "install", "--dir", p.proj, "--provider", "codex"},
		{"skill", "install"},
	} {
		if _, err = p.sh(ctx, p.proj, p.cerneBin, a...); err != nil {
			return "", err
		}
	}
	nonce = "Zorblax" + randHex()
	c := p.command(ctx, p.proj, p.cerneBin, "note", "new", nonce+" probe note", "--facet", "code", "--component", "probe", "--gist", nonce+" gist", "--force")
	c.Stdin = strings.NewReader(nonce + " probe note body.\n")
	if out, err := c.CombinedOutput(); err != nil {
		return "", fmt.Errorf("note new: %w\n%s", err, tail(string(out)))
	}
	if _, err = p.sh(ctx, p.proj, "git", "add", "-A"); err != nil {
		return "", err
	}
	if _, err = p.sh(ctx, p.proj, "git", "commit", "-q", "--no-verify", "-m", "codex probe fixture"); err != nil {
		return "", err
	}
	return nonce, nil
}

func randHex() string {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano()&0xffffffff)
	}
	defer f.Close()
	b := make([]byte, 4)
	io.ReadFull(f, b)
	return fmt.Sprintf("%x", b)
}

// observe asks Codex what it loaded, runs the turn and reads its rollout.
func (p *codexProbe) observe(ctx context.Context, o codexOpts, nonce string) (codexObs, error) {
	obs := codexObs{Nonce: nonce}
	trust := "projects={" + tomlStr(p.proj) + `={trust_level="trusted"}}`
	// Before the trust: Codex must list no project hook.
	rpc, err := p.startAppServer(ctx)
	if err != nil {
		return obs, err
	}
	obs.Disc.BeforeTrust, _, err = rpc.discover(p.proj)
	rpc.close()
	if err != nil {
		return obs, err
	}
	rpc, err = p.startAppServer(ctx, "-c", trust)
	if err != nil {
		return obs, err
	}
	obs.Disc.Hooks, obs.Disc.Skills, err = rpc.discover(p.proj)
	rpc.close()
	if err != nil {
		return obs, err
	}
	var trusted []string
	for _, h := range obs.Disc.Hooks {
		trusted = append(trusted, tomlStr(h.Key)+`={trusted_hash=`+tomlStr(h.CurrentHash)+`}`)
	}
	hookState := "hooks.state={" + strings.Join(trusted, ",") + "}"

	probeFile := filepath.Join(p.proj, "src", "probe.txt")
	var ep *endpoint
	if o.live {
		if err := prepareAuth(true, realCodexHome(), p.codexHome); err != nil {
			return obs, err
		}
	} else {
		if ep, err = newEndpoint(probeFile); err != nil {
			return obs, err
		}
		defer ep.close()
	}
	url := ""
	if ep != nil {
		url = ep.url()
	}
	args := codexConfigArgs(o.live, url, p.proj, hookState)
	prompt := nonce + " probe"
	if o.live {
		prompt += `. Add the file src/probe.txt containing x with apply_patch; if a hook blocks it, register with 'cerne work start "codex probe edit"' and try again; then run sh -c 'echo CERNE_ACTOR=$CERNE_ACTOR; echo CERNE_PROVIDER=$CERNE_PROVIDER'.`
	}
	tctx, cancel := context.WithTimeout(ctx, turnTimeout)
	defer cancel()
	// The scripted run has a second session, bound to nothing (F-0707).
	prompts := []string{prompt}
	if ep != nil {
		prompts = append(prompts, workMarker)
	}
	switch o.surface {
	case "exec":
		cargs := append([]string{"exec", "--skip-git-repo-check"}, args...)
		for _, pr := range prompts {
			if _, err := p.sh(tctx, p.proj, p.codexBin, append(cargs[:len(cargs):len(cargs)], pr)...); err != nil {
				return obs, errors.Join(err, epFailure(ep))
			}
		}
	case "app-server":
		rpc, err := p.startAppServer(tctx, args...)
		if err != nil {
			return obs, err
		}
		for _, pr := range prompts {
			if err = rpc.turn(p.proj, pr); err != nil {
				break
			}
		}
		rpc.close()
		if err != nil {
			return obs, errors.Join(err, epFailure(ep))
		}
	}
	if err := epFailure(ep); err != nil {
		return obs, err
	}
	if ep != nil {
		ep.mu.Lock()
		obs.FileAfterDeny = ep.fileAfterDeny
		ep.mu.Unlock()
	}
	_, statErr := os.Stat(probeFile)
	obs.FileAtEnd = statErr == nil
	rollouts, _ := filepath.Glob(filepath.Join(p.codexHome, "sessions", "*", "*", "*", "rollout-*.jsonl"))
	var raws [][]byte
	for _, f := range rollouts {
		raw, err := os.ReadFile(f)
		if err != nil {
			return obs, err
		}
		if bytes.Contains(raw, []byte(workMarker)) {
			obs.Unbound = raw
			continue
		}
		raws = append(raws, raw)
	}
	obs.Rollout, obs.Child, err = splitRollouts(raws)
	return obs, err
}

// splitRollouts picks the run's main rollout and the one of its subagent (F-0661)
// by session_meta: the main thread has no parent_thread_id, a subagent's names
// it and has thread_source subagent. Other threads (a reviewer's) are left out.
func splitRollouts(raws [][]byte) (parent, child []byte, err error) {
	var id string
	for _, raw := range raws {
		if r := parseRollout(raw); r.parent == "" {
			if parent != nil {
				return nil, nil, errors.New("expected one main rollout, found more")
			}
			parent, id = raw, r.id
		}
	}
	if parent == nil {
		return nil, nil, fmt.Errorf("expected one main rollout, found none in %d", len(raws))
	}
	for _, raw := range raws {
		if r := parseRollout(raw); r.parent != "" && r.parent == id && r.source == "subagent" {
			if child != nil {
				return nil, nil, errors.New("expected at most one subagent rollout, found more")
			}
			child = raw
		}
	}
	return parent, child, nil
}

func epFailure(ep *endpoint) error {
	if ep == nil {
		return nil
	}
	return ep.failure()
}

// realCodexHome is where the account's auth.json lives; read only with --live-model.
func realCodexHome() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex")
}

// ── app-server (JSON-RPC over stdio) ──

type appServer struct {
	stderr bytes.Buffer
	cmd    *exec.Cmd
	in     io.WriteCloser
	lines  chan []byte
	next   int
}

func (p *codexProbe) startAppServer(ctx context.Context, extra ...string) (*appServer, error) {
	c := p.command(ctx, p.proj, p.codexBin, append([]string{"app-server"}, extra...)...)
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	a := &appServer{cmd: c, in: in, lines: make(chan []byte, 256)}
	c.Stderr = &a.stderr
	if err := c.Start(); err != nil {
		return nil, err
	}
	go func() {
		sc := bufio.NewScanner(out)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			a.lines <- append([]byte(nil), sc.Bytes()...)
		}
		close(a.lines)
	}()
	if _, err := a.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "cerne-probe", "version": "0"}}); err != nil {
		a.close()
		return nil, fmt.Errorf("%w: %s", err, tail(a.stderr.String()))
	}
	a.send(map[string]any{"method": "initialized"})
	return a, nil
}

func (a *appServer) send(m map[string]any) {
	raw, _ := json.Marshal(m)
	a.in.Write(append(raw, '\n'))
}

// call sends one request and waits for its answer; notifications are dropped.
func (a *appServer) call(method string, params any) (json.RawMessage, error) {
	a.next++
	a.send(map[string]any{"id": a.next, "method": method, "params": params})
	return a.wait(func(m rpcMsg) bool { return m.ID == a.next && m.Method == "" })
}

type rpcMsg struct {
	ID     int             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (a *appServer) wait(done func(rpcMsg) bool) (json.RawMessage, error) {
	timeout := time.After(turnTimeout)
	for {
		select {
		case line, ok := <-a.lines:
			if !ok {
				return nil, errors.New("app-server closed its output")
			}
			var m rpcMsg
			if json.Unmarshal(line, &m) != nil {
				continue
			}
			if m.Error != nil && m.Method == "" {
				return nil, errors.New("app-server: " + m.Error.Message)
			}
			if done(m) {
				return m.Result, nil
			}
		case <-timeout:
			return nil, errors.New("app-server did not answer in time")
		}
	}
}

func (a *appServer) close() {
	a.in.Close()
	if a.cmd.Process != nil {
		a.cmd.Process.Kill()
	}
	a.cmd.Wait()
}

// discover lists the project's hooks and skills; no turn is started.
func (a *appServer) discover(proj string) (hs []codexHook, skills []string, err error) {
	raw, err := a.call("hooks/list", map[string]any{"cwds": []string{proj}})
	if err != nil {
		return nil, nil, err
	}
	var hl struct {
		Data []struct {
			Hooks []codexHook `json:"hooks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &hl); err != nil {
		return nil, nil, err
	}
	for _, d := range hl.Data {
		hs = append(hs, d.Hooks...)
	}
	raw, err = a.call("skills/list", map[string]any{"cwds": []string{proj}, "forceReload": true})
	if err != nil {
		return nil, nil, err
	}
	var sl struct {
		Data []struct {
			Skills []struct {
				Name string `json:"name"`
			} `json:"skills"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &sl); err != nil {
		return nil, nil, err
	}
	for _, d := range sl.Data {
		for _, s := range d.Skills {
			skills = append(skills, s.Name)
		}
	}
	return hs, skills, nil
}

// turn starts a thread and one turn, and waits for turn/completed.
func (a *appServer) turn(proj, prompt string) error {
	raw, err := a.call("thread/start", map[string]any{"cwd": proj, "approvalPolicy": "never"})
	if err != nil {
		return err
	}
	var ts struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(raw, &ts); err != nil || ts.Thread.ID == "" {
		return errors.New("thread/start returned no thread id")
	}
	if _, err := a.call("turn/start", map[string]any{"threadId": ts.Thread.ID, "input": []any{map[string]any{"type": "text", "text": prompt}}}); err != nil {
		return err
	}
	_, err = a.wait(func(m rpcMsg) bool { return turnCompleted(m, ts.Thread.ID) })
	return err
}

// turnCompleted is the end of thread's turn: a subagent's thread announces its
// own turn/completed, which must not end the wait (F-0661).
func turnCompleted(m rpcMsg, thread string) bool {
	var p struct {
		ThreadID string `json:"threadId"`
	}
	return m.Method == "turn/completed" && json.Unmarshal(m.Params, &p) == nil && p.ThreadID == thread
}
