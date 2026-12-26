package server

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/app"
)

// assetCSP keeps an SVG from running anything, even opened by its own URL.
const assetCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; sandbox"

// handleAssetGet serves one image of content/assets (F-0760). Neither the
// folder nor the file may be a symbolic link.
func handleAssetGet(w http.ResponseWriter, repoDir, name string) {
	if !safeSegment(name) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid image name"))
		return
	}
	dir := filepath.Join(repoDir, "content", "assets")
	p := filepath.Join(dir, name)
	media := app.AssetMediaType(name)
	dirInfo, dirErr := os.Lstat(dir)
	info, err := os.Lstat(p)
	if media == "" || dirErr != nil || !dirInfo.IsDir() || errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
		writeJSON(w, http.StatusNotFound, errorBody("image not found"))
		return
	}
	var data []byte
	if err == nil {
		data, err = os.ReadFile(p)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
		return
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", assetCSP)
	_, _ = w.Write(data)
}

// handleAssetPost stores the request body, one image, under the ?name= the
// browser gave it, and answers the stored name.
func handleAssetPost(w http.ResponseWriter, r *http.Request, repoDir, projDir string) {
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, errorBody("cross-origin request refused"))
		return
	}
	original := r.URL.Query().Get("name")
	if !safeSegment(original) {
		writeJSON(w, http.StatusBadRequest, errorBody("invalid image name"))
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, app.MaxAssetBytes))
	if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody("image larger than 10 MB"))
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("could not read the image"))
		return
	}
	name, err := app.SaveAsset(repoDir, projDir, original, data)
	switch {
	case errors.Is(err, app.ErrAsset):
		writeJSON(w, http.StatusUnsupportedMediaType, errorBody(err.Error()))
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, errorBody(err.Error()))
	default:
		writeJSON(w, http.StatusCreated, map[string]string{"name": name})
	}
}
