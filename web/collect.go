package web

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"time"
)

// collectTimeout bounds a collection started from the UI. A full run of
// every source takes minutes; this only stops one that hangs.
const collectTimeout = time.Hour

// activeRunWindow is how long a run with no end on record still counts as
// running. A run that crashed never records its end, so without this bound
// the UI would say a collection is running forever.
const activeRunWindow = time.Hour

// refreshEvery is how often a page reloads itself while a collection runs,
// so the status strip and the feed catch up without a script.
const refreshEvery = 10

// collectStatus is what the status strip shows about collections.
type collectStatus struct {
	Running bool
	Source  string    // the source being collected now, when known
	Last    time.Time // end of the most recent finished run; zero when none
}

// collectStatus reports whether a collection is running, in this server or
// in another process (`cockpit collect` or `cockpit run`) on the same
// database, and when the last one finished.
func (s *server) collectStatus(lastFinished time.Time) collectStatus {
	st := collectStatus{Running: s.collecting.Load(), Last: lastFinished}
	active, err := s.d.Store.ActiveRuns(s.now().Add(-activeRunWindow))
	if err != nil {
		log.Printf("web: active runs: %v", err)
		return st
	}
	if len(active) > 0 {
		st.Running = true
		st.Source = active[0]
	}
	return st
}

// handleCollect starts a collection of every enabled source in the
// background and sends the browser back to the page it came from, where the
// status strip shows the collection running. It refuses to start a second
// collection while one runs, here or in another process.
func (s *server) handleCollect(w http.ResponseWriter, r *http.Request) {
	if s.d.Collect == nil {
		s.renderError(w, http.StatusServiceUnavailable, "Este servidor não coleta vagas. Rode cockpit collect.")
		return
	}
	back := refererPath(r)
	if s.collectStatus(time.Time{}).Running {
		redirect(w, r, back)
		return
	}
	if !s.collecting.CompareAndSwap(false, true) {
		redirect(w, r, back)
		return
	}
	go func() {
		defer s.collecting.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), collectTimeout)
		defer cancel()
		if err := s.d.Collect(ctx); err != nil {
			log.Printf("web: collect: %v", err)
		}
	}()
	redirect(w, r, back)
}

// refererPath is the local path and query of the page the form was posted
// from, or the feed when there is none.
func refererPath(r *http.Request) string {
	u, err := url.Parse(r.Referer())
	if err != nil || u.Host != r.Host {
		return "/"
	}
	p := u.EscapedPath()
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return safeBack(p, "/")
}
