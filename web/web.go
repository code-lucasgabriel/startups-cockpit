// Package web serves the cockpit's local web UI: feed, job detail, tracks
// and pipeline. It is server-rendered with html/template and has no external
// assets, so it works offline.
package web

import (
	"net/http"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
	"github.com/code-lucasgabriel/startups-cockpit/store"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// Deps is everything the UI needs. The CLI's `serve` command builds it.
type Deps struct {
	Store   *store.Store
	Profile *profile.Profile
	Config  profile.Config
	Tracks  map[string]*tracks.Track
	Now     func() time.Time // nil means time.Now
}

// New returns the UI's HTTP handler.
func New(d Deps) (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("startups-cockpit"))
	})
	return mux, nil
}
