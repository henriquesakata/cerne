package app

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// Delivery carries the already-resolved URLs of the commit/MR that delivered
// a feature (F-0179). Fields are optional; the zero value means "no delivery
// captured".
type Delivery struct {
	CommitURL string
	MRURL     string
}

// ErrDeliveryInvalid is the sentinel for a --commit/--mr value that is
// neither an http(s) URL nor (for --commit) a bare SHA.
var ErrDeliveryInvalid = errors.New("invalid delivery link")

// ErrDeliveryNoTemplate is the sentinel for a bare commit SHA given without a
// usable [delivery] commit_url template in .cernerc.
var ErrDeliveryNoTemplate = errors.New("no [delivery] commit_url template configured")

// ErrDeliveryState is the sentinel for a post-hoc delivery update on a
// feature whose state does not accept one: only in_development, implemented
// and done do (done takes the data only, F-0355) — rejected/superseded stay
// closed and pre-development states have nothing delivered yet.
var ErrDeliveryState = errors.New("feature state does not accept delivery links")

// shaRe matches a bare git commit SHA (short to full form).
var shaRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

const shaPlaceholder = "{sha}"

// prPlaceholder marks the PR number in the [delivery] pr_url template (F-0355).
const prPlaceholder = "{n}"

// mrRefRe matches the short PR/MR reference of --mr: #<n> or !<n>.
var mrRefRe = regexp.MustCompile(`^[#!](\d+)$`)

// ErrDeliveryNoPRTemplate is the sentinel for a #<n>/!<n> --mr reference given
// without a usable [delivery] pr_url template in .cernerc.
var ErrDeliveryNoPRTemplate = errors.New("no [delivery] pr_url template configured")

// deliveryErr is an error whose text is fixed by the spec, matched through is.
type deliveryErr struct {
	msg string
	is  error
}

func (e deliveryErr) Error() string { return e.msg }
func (e deliveryErr) Unwrap() error { return e.is }

// ResolveDelivery validates the --commit/--mr input and resolves a bare SHA
// through the [delivery] commit_url template, so every stored delivery link
// is a full URL. It fails fast — callers run it before any write.
func ResolveDelivery(cfg project.Config, commit, mr string) (Delivery, error) {
	var d Delivery
	if mr != "" {
		if m := mrRefRe.FindStringSubmatch(mr); m != nil {
			tmpl := cfg.Delivery.PRURL
			if !strings.Contains(tmpl, prPlaceholder) {
				return Delivery{}, deliveryErr{msg: fmt.Sprintf("--mr %s needs [delivery] pr_url in .cernerc", mr), is: ErrDeliveryNoPRTemplate}
			}
			d.MRURL = strings.ReplaceAll(tmpl, prPlaceholder, m[1])
		} else if !isHTTPURL(mr) {
			return Delivery{}, fmt.Errorf("%w: --mr must be an http(s) URL or #<n>/!<n>, got %q", ErrDeliveryInvalid, mr)
		} else {
			d.MRURL = mr
		}
	}
	switch {
	case commit == "":
	case isHTTPURL(commit):
		d.CommitURL = commit
	case shaRe.MatchString(commit):
		tmpl := cfg.Delivery.CommitURL
		if !strings.Contains(tmpl, shaPlaceholder) {
			return Delivery{}, fmt.Errorf("%w: pass a full commit URL or set [delivery] commit_url = \"https://…/%s\" in .cernerc", ErrDeliveryNoTemplate, shaPlaceholder)
		}
		d.CommitURL = strings.ReplaceAll(tmpl, shaPlaceholder, commit)
	default:
		return Delivery{}, fmt.Errorf("%w: --commit must be an http(s) URL or a 7-40 hex SHA, got %q", ErrDeliveryInvalid, commit)
	}
	return d, nil
}

// isHTTPURL reports whether s looks like an absolute http(s) URL.
func isHTTPURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// SetFeatureDelivery is the post-hoc capture (F-0179): the definitive commit
// SHA often only exists after the squash-merge, past the complete. It adds the
// links to an in_development, implemented or done feature (replace swaps them,
// addDelivery), appends a
// feature.delivered event and commits through the normal snapshot path —
// state and lifecycle documents untouched. Precedent for mutating implemented
// metadata: feature retag.
func SetFeatureDelivery(repoDir, projDir, id string, d Delivery, replace bool) error {
	if d == (Delivery{}) {
		return fmt.Errorf("%w: nothing to record — pass --commit and/or --mr", ErrDeliveryInvalid)
	}
	return MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("feature %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if f.State != domain.StateInDevelopment && f.State != domain.StateImplemented && f.State != domain.StateDone {
			return "", fmt.Errorf("%w: %s is %s", ErrDeliveryState, id, f.State)
		}
		addDelivery(&f, d, replace)
		f.UpdatedAt = time.Now().UTC()
		// Only an implemented feature's result carries the block: a draft gets it
		// at complete, and a done result is history, left untouched (F-0355).
		if f.State == domain.StateImplemented {
			if err := stampDeliveryInResult(repoDir, f); err != nil {
				return "", err
			}
		}
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		payload := map[string]string{}
		if d.CommitURL != "" {
			payload["commit_url"] = d.CommitURL
		}
		if d.MRURL != "" {
			payload["mr_url"] = d.MRURL
		}
		if replace {
			payload["replace"] = "true" // the earlier links of that kind were dropped (F-0554)
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, "feature.delivered", payload, EventActor())); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: deliver %s", id), nil
	})
}

// addDelivery records d on f (F-0554): a link f does not have yet goes after
// the recorded ones, in recording order, and one it has is not repeated. With
// replace, the list of each kind d carries becomes that link alone (the fix
// for a link recorded by mistake); a kind d does not carry stays.
func addDelivery(f *store.Feature, d Delivery, replace bool) {
	f.DeliveryCommitURLs = withLink(f.DeliveryCommits(), d.CommitURL, replace)
	f.DeliveryMRURLs = withLink(f.DeliveryMRs(), d.MRURL, replace)
}

func withLink(list []string, url string, replace bool) []string {
	switch {
	case url == "":
		return list
	case replace:
		return []string{url}
	case slices.Contains(list, url):
		return list
	}
	return append(list, url)
}

// lastDelivery is the last PR and the last commit recorded on f, "" when none:
// what a one-line reader (mirror, next, the branch warning) speaks of (F-0554).
func lastDelivery(f store.Feature) (mr, commit string) {
	if l := f.DeliveryMRs(); len(l) > 0 {
		mr = l[len(l)-1]
	}
	if l := f.DeliveryCommits(); len(l) > 0 {
		commit = l[len(l)-1]
	}
	return mr, commit
}

// stampDeliveryInResult writes f's "## Entrega" block into its result.md in the
// backend clone (F-0355). A feature with no delivery link leaves the result
// alone; the write joins the caller's critical section.
func stampDeliveryInResult(repoDir string, f store.Feature) error {
	commits, prs := f.DeliveryCommits(), f.DeliveryMRs()
	if len(commits) == 0 && len(prs) == 0 {
		return nil
	}
	path := FeatureDocPath(repoDir, f.ID, "result.md")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil // no result to carry the block
	}
	if err != nil {
		return err
	}
	body := StampDelivery(string(raw), commits, prs)
	if body == string(raw) {
		return nil
	}
	return os.WriteFile(path, []byte(body), 0o644)
}

// stampMarkedInResult writes the line of the marked criteria into f's result in
// the backend clone (F-0795), with or without a delivery link; the write joins
// the caller's critical section.
func stampMarkedInResult(repoDir string, f store.Feature, marked []int) error {
	path := FeatureDocPath(repoDir, f.ID, "result.md")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	body := stampMarked(string(raw), marked, store.DocsLanguage(repoDir))
	if body == string(raw) {
		return nil
	}
	return os.WriteFile(path, []byte(body), 0o644)
}
