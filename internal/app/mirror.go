package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/tracker"
)

// The mirror core (F-0449, D-0009) knows only the IssueTracker contract: it
// hands each tracker cerne's own state in a tracker.Item and the adapter maps
// it. Nothing here names a tracker kind.

// Refusals of the mirror.
var (
	ErrMirrorOff       = errors.New("mirror is off")
	ErrMirrorText      = errors.New("a public title and summary are required")
	ErrUnknownTracker  = errors.New("unknown tracker")
	ErrAlreadyMirrored = errors.New("card is already mirrored")
)

// mirrorTimeout bounds the whole tracker round of one transition, and each
// card in a sync; a variable so a test can shrink it.
var mirrorTimeout = 5 * time.Second

// mirrorOff is the refusal of a mirror command while mirror.enabled is off.
func mirrorOff(projDir string) error {
	return project.WithElsewhere(fmt.Errorf("%w: a human turns on mirror.enabled in the Settings screen of cerne ui", ErrMirrorOff), projDir, "mirror.enabled")
}

// MirrorFeature publishes card id to the tracker named trackerName ("" = the
// first of mirror.trackers) with the public title and summary a human gave,
// then records the link on the card. An agent is refused before anything is
// read. The issue is created outside the backend lock; the link is written
// inside it, re-checked there.
func MirrorFeature(repoDir, projDir, id, trackerName, title, summary string) (store.Feature, error) {
	if err := checkHumanMirror(); err != nil {
		return store.Feature{}, err
	}
	title, summary = strings.TrimSpace(title), strings.TrimSpace(summary)
	if title == "" || summary == "" {
		return store.Feature{}, fmt.Errorf("%w: pass --title and --summary, the text the issue shows publicly", ErrMirrorText)
	}
	cfg := project.MirrorSettings(projDir)
	if !cfg.Enabled {
		return store.Feature{}, mirrorOff(projDir)
	}
	tc, err := pickTracker(cfg, trackerName)
	if err != nil {
		return store.Feature{}, err
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return store.Feature{}, err
	}
	if f.Mirror != nil {
		return store.Feature{}, fmt.Errorf("%w: %s -> %s", ErrAlreadyMirrored, id, f.Mirror.URL)
	}
	tr, err := tracker.New(tc)
	if err != nil {
		return store.Feature{}, err
	}
	link := store.MirrorRef{Tracker: tc.Name, Kind: tc.Kind, Title: title, Summary: summary}
	ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
	defer cancel()
	it := mirrorItem(repoDir, f, link, cfg, tr)
	// No issue yet to ask the adapter about: hold whenever the card would;
	// a kind no merge closes ignores it (B-0079).
	it.HoldOpen = holdOpen(ctx, projDir, f, cfg)
	r, createErr := tr.Create(ctx, it)
	if r.URL == "" {
		return store.Feature{}, fmt.Errorf("mirror %s -> %s: %w", id, tc.Name, createErr)
	}
	// The issue exists even when its state did not land: record the link, so
	// a retry cannot publish a twin and the sync reapplies the state.
	link.ID, link.URL = r.ID, r.URL
	var out store.Feature
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			return "", err
		}
		if f.Mirror != nil {
			return "", fmt.Errorf("%w: %s -> %s (an issue was also created at %s)", ErrAlreadyMirrored, id, f.Mirror.URL, r.URL)
		}
		l := link
		f.Mirror = &l
		f.UpdatedAt = time.Now().UTC()
		if err := store.SaveFeature(repoDir, f); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "feature.mirrored", map[string]string{"tracker": tc.Name, "url": r.URL}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		out = f
		return fmt.Sprintf("cerne: mirror %s to %s", id, tc.Name), nil
	})
	if err != nil {
		return store.Feature{}, err
	}
	if createErr != nil {
		return out, fmt.Errorf("mirror %s -> %s: the issue is at %s but its state did not land: %w; run 'cerne mirror sync'", id, tc.Name, r.URL, createErr)
	}
	return out, nil
}

// pickTracker finds the tracker named name in cfg; "" is the first one.
func pickTracker(cfg project.MirrorConfig, name string) (tracker.Config, error) {
	if len(cfg.Trackers) == 0 {
		return tracker.Config{}, fmt.Errorf("%w: mirror.trackers is empty; a human adds one in the Settings screen of cerne ui", ErrUnknownTracker)
	}
	if name == "" {
		return cfg.Trackers[0], nil
	}
	names := make([]string, len(cfg.Trackers))
	for i, t := range cfg.Trackers {
		if t.Name == name {
			return t, nil
		}
		names[i] = t.Name
	}
	return tracker.Config{}, fmt.Errorf("%w %q (configured: %s)", ErrUnknownTracker, name, strings.Join(names, ", "))
}

// mirrorItem is everything cerne publishes about f: its state, the public text
// the link holds, and the successor's issue when f is superseded by a card
// mirrored on the same tracker, an issue tr owns. A successor on another
// tracker is not cited (its address is not this tracker's audience's to see),
// nor a stored link the contract finds malformed.
func mirrorItem(repoDir string, f store.Feature, link store.MirrorRef, cfg project.MirrorConfig, tr tracker.IssueTracker) tracker.Item {
	it := tracker.Item{CardID: f.ID, State: f.State, Title: link.Title, Summary: link.Summary, NoReopen: cfg.CloseOn == "merge"}
	if f.State == domain.StateSuperseded && f.SupersededBy != "" {
		if s, err := store.LoadFeature(repoDir, f.SupersededBy); err == nil && s.Mirror != nil && s.Mirror.Tracker == link.Tracker {
			if r := (tracker.Ref{Tracker: s.Mirror.Tracker, ID: s.Mirror.ID, URL: s.Mirror.URL}); tr.Owns(r) {
				it.Successor = &r
			}
		}
	}
	return it
}

// holdOpen reports whether f's issue waits for the merge (B-0079): under
// close_on = "merge" a done card with a delivery closes its issue only once
// the forge confirms the delivery on the default branch. In doubt (no forge,
// no answer within ctx) it holds: closing before the merge is the defect it
// guards. Only a done card with a delivery costs a forge call.
func holdOpen(ctx context.Context, projDir string, f store.Feature, cfg project.MirrorConfig) bool {
	if cfg.CloseOn != "merge" || f.State != domain.StateDone || len(f.DeliveryMRs())+len(f.DeliveryCommits()) == 0 {
		return false
	}
	pc, _, err := project.LoadConfig(projDir)
	return err != nil || !deliveryMerged(ctx, pc, projDir, f)
}

// closesOnMerge reports whether tr writes a closing word for r, so a merge
// that cites the issue closes it: asked of the adapter (its CommitRef), never
// by kind (D-0009).
func closesOnMerge(tr tracker.IssueTracker, r tracker.Ref) bool {
	return strings.HasPrefix(tr.CommitRef(r, "", true), "Closes")
}

// mirrorClosesOnMerge is closesOnMerge for the link m on its configured
// tracker; false for no link or a tracker no longer configured.
func mirrorClosesOnMerge(cfg project.MirrorConfig, m *store.MirrorRef) bool {
	if m == nil {
		return false
	}
	k := slices.IndexFunc(cfg.Trackers, func(t tracker.Config) bool { return t.Name == m.Tracker })
	if k < 0 {
		return false
	}
	tr, err := tracker.New(cfg.Trackers[k])
	return err == nil && closesOnMerge(tr, tracker.Ref{Tracker: m.Tracker, ID: m.ID, URL: m.URL})
}

// mirrorAfterTransition moves the issue of each mirrored card among ids to the
// card's stored state, under one mirrorTimeout for the whole round, and
// returns a warning line per card whose tracker failed or did not answer in
// time. The transition is already committed: a failure never undoes it, and
// 'cerne mirror sync' reapplies the state. With the mirror off it only reads
// the settings.
func mirrorAfterTransition(repoDir, projDir string, ids []string) []string {
	cfg := project.MirrorSettings(projDir)
	if !cfg.Enabled {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
	defer cancel()
	var warnings []string
	for _, id := range ids {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || f.Mirror == nil {
			continue
		}
		if err := applyMirror(ctx, repoDir, projDir, f, cfg, false); err != nil {
			line := fmt.Sprintf("cerne: mirror %s -> %s: %v", id, f.Mirror.Tracker, err)
			if !errors.As(err, new(notOwnedError)) { // a sync cannot fix a link on another repository
				line += "; run 'cerne mirror sync'"
			}
			warnings = append(warnings, line)
		}
	}
	return warnings
}

// applyMirror moves the issue f is linked to toward f's state, on the tracker
// the link names; a tracker renamed or removed since is no fallback to another.
// knownClosed says the caller already saw the issue closed: no merge is left
// to wait for, so the forge is not asked (B-0079).
func applyMirror(ctx context.Context, repoDir, projDir string, f store.Feature, cfg project.MirrorConfig, knownClosed bool) error {
	k := slices.IndexFunc(cfg.Trackers, func(t tracker.Config) bool { return t.Name == f.Mirror.Tracker })
	if k < 0 {
		return fmt.Errorf("tracker %s not configured in mirror.trackers: %w", f.Mirror.Tracker, ErrUnknownTracker)
	}
	tr, err := tracker.New(cfg.Trackers[k])
	if err != nil {
		return err
	}
	r := tracker.Ref{Tracker: f.Mirror.Tracker, ID: f.Mirror.ID, URL: f.Mirror.URL}
	if !tr.Owns(r) {
		return notOwnedError{link: r.URL, trackerURL: cfg.Trackers[k].URL}
	}
	it := mirrorItem(repoDir, f, *f.Mirror, cfg, tr)
	if !knownClosed && closesOnMerge(tr, r) {
		it.HoldOpen = holdOpen(ctx, projDir, f, cfg)
	}
	return tr.Update(ctx, r, it)
}

// notOwnedError is a card's link to an issue the tracker of that name no
// longer owns: the tracker was re-pointed to another repository since.
type notOwnedError struct{ link, trackerURL string }

func (e notOwnedError) Error() string {
	link := e.link
	if strings.ContainsFunc(link, unicode.IsControl) { // a forged link: never a raw line break in a warning
		link = strconv.Quote(link)
	}
	return fmt.Sprintf("link %s is not on %s; re-link or restore the tracker", link, e.trackerURL)
}

// transitionIDs is every card a transition moved: the card itself, the epics
// its start propagated to, and the children its cascade carried.
func transitionIDs(id string, propagated []string, moved []store.Feature) []string {
	ids := append([]string{id}, propagated...)
	for _, c := range moved {
		ids = append(ids, c.ID)
	}
	return ids
}

// MirrorSyncReport is what one sync did: the ideas it imported (ids), the
// cards it created from and approved by their issue's status (ids, F-0567),
// the cards whose
// issue it brought to their state (ids), and one warning line per tracker or
// card that failed.
type MirrorSyncReport struct {
	Ideas, Approved, Applied, Warnings []string
	Cards                              []string           // cards created from an issue already approved (F-0567)
	Promoted                           []string           // cards promoted from an idea whose issue reached an approval status (F-0570)
	Trackers                           []MirrorTrackerRun // one per configured tracker, in order
	Notes                              []string           // printed, never fails the command
}

// SyncMirror imports, as active ideas, the open issues of every tracker that
// no card or idea is linked to (filtered by the tracker's label), all in one
// commit, then reapplies the state of every mirrored card: the way back from
// a transition whose tracker round failed. The link's URL is the idempotency
// key, checked again inside the lock against the backend's tip, so a second
// sync imports nothing. A tracker or card that fails is a warning, not an
// error. ponytail: sequential, one card at a time; parallelize if a sync gets slow.
func SyncMirror(repoDir, projDir string) (MirrorSyncReport, error) {
	return syncMirror(repoDir, projDir, true)
}

// ImportMirror is SyncMirror's quick half (F-0487): it only imports new outside
// issues as ideas, so cerne ui can look for them every few seconds without
// touching each mirrored card's issue. It writes the last-sync record only when
// it imported something.
func ImportMirror(repoDir, projDir string) (MirrorSyncReport, error) {
	return syncMirror(repoDir, projDir, false)
}

func syncMirror(repoDir, projDir string, cards bool) (MirrorSyncReport, error) {
	var rep MirrorSyncReport
	cfg := project.MirrorSettings(projDir)
	if !cfg.Enabled {
		return rep, mirrorOff(projDir)
	}
	linked, err := linkedURLs(repoDir)
	if err != nil {
		return rep, err
	}
	var fresh []store.Idea
	status := map[string]string{}      // each listed issue's status, by URL (F-0567)
	var approvedOutside []outsideIssue // issues no card holds, already approved (F-0567)
	trackerGate := projectGates(projDir).ApproveGate() == project.GateTracker
	// open is each tracker's whole open list, when the sync read all of it (no
	// label, under the cap): an issue missing from it is closed (B-0079).
	open := map[string]map[string]bool{}
	rep.Trackers = make([]MirrorTrackerRun, len(cfg.Trackers))
	runs := map[string]*MirrorTrackerRun{}
	for i, tc := range cfg.Trackers {
		rep.Trackers[i] = MirrorTrackerRun{Name: tc.Name, Errors: []string{}}
		runs[tc.Name] = &rep.Trackers[i]
	}
	for _, tc := range cfg.Trackers {
		remotes, err := listOpen(tc)
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync <- %s: %v", tc.Name, err))
			runs[tc.Name].Errors = append(runs[tc.Name].Errors, err.Error())
			continue
		}
		if len(remotes) >= mirrorListCap {
			rep.Notes = append(rep.Notes, listCapNote(tc))
		} else if tc.Label == "" {
			open[tc.Name] = map[string]bool{}
			for _, r := range remotes {
				open[tc.Name][r.URL] = true
			}
		}
		for _, r := range remotes {
			status[r.URL] = r.Status
			if !linked[r.URL] {
				approved := trackerGate && approvalStatus(cfg, tc.Name, r.Status)
				if approved && !cards { // arrives as a card in the next full sync, not as an idea (B-0157)
					continue
				}
				linked[r.URL] = true
				runs[tc.Name].Imported++
				if approved {
					approvedOutside = append(approvedOutside, outsideIssue{tc, r})
					continue
				}
				fresh = append(fresh, importedIdea(tc, r))
			}
		}
	}
	for _, in := range approvedOutside {
		f, created, err := createCardFromIssue(repoDir, projDir, in.tc, in.r)
		switch {
		case errors.Is(err, ErrSimilarExists) || errors.Is(err, ErrDuplicateTitle): // a title like a live card's: the issue arrives as an idea
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync <- %s %s: no card (%v); imported as an idea", in.tc.Name, in.r.ID, err))
			fresh = append(fresh, importedIdea(in.tc, in.r))
		case err != nil: // left unlinked: the next sync tries again
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror sync <- %s %s: no card: %v", in.tc.Name, in.r.ID, err))
		case created:
			rep.Cards = append(rep.Cards, f.ID)
		}
	}
	if len(fresh) > 0 {
		if rep.Ideas, err = saveImportedIdeas(repoDir, projDir, fresh); err != nil {
			return rep, err
		}
	}
	if !cards {
		if len(rep.Ideas) > 0 {
			if err := recordImport(repoDir, rep); err != nil {
				rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: last sync not recorded: %v", err))
			}
		}
		return rep, nil
	}
	// Before the approvals: a promoted card is approved in the same sync.
	if err := promoteFromTracker(repoDir, projDir, cfg, status, &rep); err != nil {
		return rep, err
	}
	// Before the state goes back out: an approved card's issue keeps its status.
	if err := approveFromTracker(repoDir, projDir, cfg, status, &rep); err != nil {
		return rep, err
	}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return rep, err
	}
	for _, f := range features {
		if f.Mirror == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
		list, whole := open[f.Mirror.Tracker]
		err := applyMirror(ctx, repoDir, projDir, f, cfg, whole && !list[f.Mirror.URL])
		cancel()
		if err != nil {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("cerne: mirror %s -> %s: %v", f.ID, f.Mirror.Tracker, err))
			if run := runs[f.Mirror.Tracker]; run != nil {
				run.Errors = append(run.Errors, fmt.Sprintf("%s: %v", f.ID, err))
			}
			continue
		}
		rep.Applied = append(rep.Applied, f.ID)
		if run := runs[f.Mirror.Tracker]; run != nil {
			run.Synced++
		}
	}
	if err := recordLastSync(repoDir, rep); err != nil {
		rep.Notes = append(rep.Notes, fmt.Sprintf("cerne: mirror sync: last sync not recorded: %v", err))
	}
	return rep, nil
}

// importedIdea is the idea an outside issue arrives as (F-0449).
func importedIdea(tc tracker.Config, r tracker.Remote) store.Idea {
	m := store.MirrorRef{Tracker: tc.Name, Kind: tc.Kind, ID: r.ID, URL: r.URL}
	return store.Idea{Title: ideaTitle(r), Body: ideaBody(r.Body), Mirror: &m}
}

// outsideIssue is an outside issue and the tracker that listed it.
type outsideIssue struct {
	tc tracker.Config
	r  tracker.Remote
}

// linkedURLs is the issue URL of every card and idea linked to one.
func linkedURLs(repoDir string) (map[string]bool, error) {
	urls := map[string]bool{}
	features, err := store.LoadAllFeatures(repoDir)
	if err != nil {
		return nil, err
	}
	for _, f := range features {
		if f.Mirror != nil {
			urls[f.Mirror.URL] = true
		}
	}
	ideas, err := store.LoadAllIdeas(repoDir)
	if err != nil {
		return nil, err
	}
	for _, i := range ideas {
		if i.Mirror != nil {
			urls[i.Mirror.URL] = true
		}
	}
	return urls, nil
}

// listOpen lists tc's open issues carrying its label, under mirrorTimeout.
func listOpen(tc tracker.Config) ([]tracker.Remote, error) { return listOpenLabeled(tc, tc.Label) }

// listCapNote tells that tc's list stopped at the cap, so issues past it were
// not read, and what to do about it (F-0469).
func listCapNote(tc tracker.Config) string {
	if tc.Label != "" {
		return fmt.Sprintf("cerne: mirror sync <- %s: %d or more open issues carry label %q; issues past the first %d were not imported. They are imported once fewer than %d open issues carry it.", tc.Name, mirrorListCap, tc.Label, mirrorListCap, mirrorListCap)
	}
	return fmt.Sprintf("cerne: mirror sync <- %s: listed %d open issues, the most one sync reads; issues past them were not imported. Set a label on the tracker record so only the issues to import are listed.", tc.Name, mirrorListCap)
}

// listOpenLabeled lists tc's open issues carrying label ("" = every one), under mirrorTimeout.
func listOpenLabeled(tc tracker.Config, label string) ([]tracker.Remote, error) {
	tr, err := tracker.New(tc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), mirrorTimeout)
	defer cancel()
	return tr.ListOpen(ctx, label)
}

// Bounds of an outside issue's text at import (F-0449).
const (
	maxIdeaTitle = 256     // characters
	maxIdeaBody  = 8 << 10 // bytes
)

// ideaTitle is an outside issue's title on one printable line of at most
// maxIdeaTitle characters; its URL when it has none.
func ideaTitle(r tracker.Remote) string {
	t := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, r.Title)
	if t = strings.Join(strings.Fields(t), " "); t == "" {
		return r.URL
	}
	if rs := []rune(t); len(rs) > maxIdeaTitle {
		t = string(rs[:maxIdeaTitle])
	}
	return t
}

// ideaBody is an outside issue's body with no control character but its line
// breaks and tabs, cut at maxIdeaBody bytes on a character boundary.
func ideaBody(b string) string {
	b = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c != '\n' && c != '\t' && unicode.IsControl(c) {
			return -1
		}
		return c
	}, b))
	if len(b) <= maxIdeaBody {
		return b
	}
	n := maxIdeaBody
	for n > 0 && !utf8.RuneStart(b[n]) {
		n--
	}
	return b[:n]
}

// MirrorTrailers is the commit trailer ("Refs: …", or "Closes: …" with
// close_on = "merge") that cites the issue of each mirrored card among
// cardIDs, on that card's own tracker and relative to the [delivery]
// commit_url. Only the cards handed over are cited. A card it cannot cite
// (not mirrored, unknown, its tracker gone) is skipped: it never errors,
// because the hook that calls it is fail-open.
func MirrorTrailers(repoDir, projDir string, cardIDs []string) []string {
	cfg := project.MirrorSettings(projDir)
	if !cfg.Enabled || len(cardIDs) == 0 {
		return nil
	}
	commitURL := deliveryCommitURL(projDir)
	var out []string
	for _, id := range cardIDs {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil || f.Mirror == nil {
			continue
		}
		k := slices.IndexFunc(cfg.Trackers, func(t tracker.Config) bool { return t.Name == f.Mirror.Tracker })
		if k < 0 {
			continue
		}
		tr, err := tracker.New(cfg.Trackers[k])
		if err != nil {
			continue
		}
		r := tracker.Ref{Tracker: f.Mirror.Tracker, ID: f.Mirror.ID, URL: f.Mirror.URL}
		if !tr.Owns(r) {
			continue
		}
		out = append(out, tr.CommitRef(r, commitURL, cfg.CloseOn == "merge"))
	}
	return out
}

// deliveryCommitURL is delivery.commit_url, through the settings registry.
func deliveryCommitURL(projDir string) string {
	for _, s := range project.ResolveSettings(projDir).Settings {
		if s.ID == "delivery.commit_url" {
			v, _ := s.Value.(string)
			return v
		}
	}
	return ""
}
