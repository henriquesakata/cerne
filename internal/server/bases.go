package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitaddr"
)

// The Linked bases page of Settings (F-0768), over the functions of 'cerne
// backend link' and 'unlink'. 'cerne serve' mounts only the list; what writes,
// tests an access or refreshes is taken from the local ui alone. It is a
// person's act, and the person at the form is the owner.

func baseRoutes() []dataRoute {
	return []dataRoute{
		{"GET", "/bases", true, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleBasesGet(w, r, projDir)
		}},
		{"POST", "/bases", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleBaseLink(w, r, projDir)
		}},
		{"PUT", "/bases/order", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			var req struct{ Names []string }
			baseWrite(w, r, &req, func() error { return app.OrderBases(projDir, req.Names) })
		}},
		{"PUT", "/bases/{name}/components", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			var req struct{ Components []string }
			baseWrite(w, r, &req, func() error { return app.SetBaseComponents(projDir, r.PathValue("name"), req.Components) })
		}},
		{"POST", "/bases/{name}/refresh", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			baseWrite(w, r, nil, func() error { return app.RefreshNamedBase(projDir, r.PathValue("name")) })
		}},
		{"DELETE", "/bases/{name}", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			baseWrite(w, r, nil, func() error { return app.UnlinkBase(projDir, r.PathValue("name")) })
		}},
		// How many documents cite it, asked when the unlink is being confirmed.
		{"GET", "/bases/{name}/citations", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			docs, err := app.CitingDocs(repoDir, r.PathValue("name"))
			writeAnswer(w, map[string]any{"documents": append([]string{}, docs...)}, err)
		}},
	}
}

// handleBasesGet is GET /api/bases: the bases as the page shows them. A list
// the registry refuses comes as invalid, with why.
func handleBasesGet(w http.ResponseWriter, r *http.Request, projDir string) {
	views, err := app.ViewBases(projDir)
	out := map[string]any{"bases": views, "writable": !servedRemotely(r)}
	if err != nil {
		out["bases"], out["invalid"] = []app.BaseView{}, err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// handleBaseLink is POST /api/bases, body {"name","url","branch"}: the access,
// the copy and only then the line, as the command does it. It stays open while
// the first copy is made.
func handleBaseLink(w http.ResponseWriter, r *http.Request, projDir string) {
	var req struct{ Name, URL, Branch string }
	baseWrite(w, r, &req, func() error {
		_, err := app.LinkBase(projDir, req.Name, req.URL, req.Branch)
		if err != nil {
			return &typedError{err, []string{req.URL, req.Name, req.Branch}}
		}
		return nil
	})
}

// typedError is a refusal of what was typed: the answer repeats no password and
// no user of an address.
type typedError struct {
	err   error
	typed []string
}

func (e *typedError) Error() string {
	msg := e.err.Error()
	for _, v := range e.typed {
		if v != "" {
			msg = app.HideAddressUser(strings.ReplaceAll(msg, v, gitaddr.Redact(v)), v)
		}
	}
	return msg
}

func (e *typedError) Unwrap() error { return e.err }

// baseWrite is one write of the page: from the local ui only, req its body when
// it has one.
func baseWrite(w http.ResponseWriter, r *http.Request, req any, run func() error) {
	if !localWrite(w, r) {
		return
	}
	if req != nil {
		if err := json.NewDecoder(r.Body).Decode(req); err != nil {
			writeJSON(w, http.StatusBadRequest, errorBody("invalid request body"))
			return
		}
	}
	err := run()
	// The other screens re-read the bases, after a failed refresh too.
	settingsBroadcast()
	if err != nil {
		baseFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct{}{})
}

// baseFailed answers a refused write with its code and the field to correct.
func baseFailed(w http.ResponseWriter, err error) {
	code, field := app.BaseRefusal(err)
	status := http.StatusUnprocessableEntity
	switch code {
	case "":
		writeConfigError(w, err)
		return
	case "no_such_base":
		status = http.StatusNotFound
	case "changed", "busy":
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error(), "code": code, "field": field})
}
