package app

// CatchUpIndex brings the search index up to the clone's HEAD after a refresh
// moved the clone (F-0575): a fetched teammate change is a backend change the
// index never saw. Callers are the points that move the clone — the read
// refresh, the ui pull loop and the session-start refresh. It is the write
// path's refreshIndex (under the backend lock, up to the HEAD it reads itself)
// minus building a missing index: search and ask build that on first use.
func CatchUpIndex(repoDir string) { refreshIndex(repoDir, false) }
