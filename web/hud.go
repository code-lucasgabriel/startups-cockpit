package web

import (
	"fmt"
	"html/template"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/pipeline"
	"github.com/code-lucasgabriel/startups-cockpit/tracks"
)

// hud is the status strip shown on every page: the cockpit's annunciator
// panel. Each light is on when something needs attention.
type hud struct {
	OK           bool // false when the store could not be read; lights stay dark
	Clock        string
	SourcesOK    int
	SourcesTotal int
	FollowUps    int
	DueReviews   int
	Streak       int
	Active       int // applications in progress (applied → offer)
}

// SourcesAlert is on when any source that ran is unhealthy.
func (h hud) SourcesAlert() bool { return h.SourcesOK < h.SourcesTotal }

// hud reads the status strip. Errors leave the strip dark instead of
// failing the page: the strip is a summary, never the page's main content.
func (s *server) hud() hud {
	now := s.now()
	h := hud{Clock: now.Format("02/01 15:04")}
	health, err := s.d.Store.SourceHealth()
	if err != nil {
		return h
	}
	for _, st := range health {
		if s.sourceDisabled(st.Source) {
			continue
		}
		h.SourcesTotal++
		if st.Healthy {
			h.SourcesOK++
		}
	}
	ev, err := s.d.Store.ListEvidence("")
	if err != nil {
		return h
	}
	apps, err := s.d.Store.ListApplications()
	if err != nil {
		return h
	}
	h.FollowUps = len(pipeline.FollowUps(apps, now, pipeline.DefaultFollowUpAfter))
	for _, a := range apps {
		switch a.State {
		case model.StateApplied, model.StateScreening, model.StateInterviewing, model.StateOffer:
			h.Active++
		}
	}
	var practiced []model.Evidence
	for _, t := range s.d.Tracks {
		h.DueReviews += len(tracks.DueReviews(t, ev, now))
		for _, list := range counting(t, ev) {
			practiced = append(practiced, list...)
		}
	}
	h.Streak = tracks.Streak(practiced, now, now.Location())
	h.OK = true
	return h
}

// Gauge geometry: a 270° arc drawn as an SVG path with pathLength 100, so a
// 0-100 value maps straight onto stroke-dasharray. Values are attributes,
// not inline styles, so the strict content policy still holds.
const (
	gaugeArc  = "M 24.64 95.36 A 50 50 0 1 1 95.36 95.36"
	gaugeTick = "M 30.3 89.7 A 42 42 0 1 1 89.7 89.7"
)

// level buckets a 0-100 value for coloring: lo < 40 ≤ mid < 70 ≤ hi.
func level(v int) string {
	switch {
	case v >= 70:
		return "hi"
	case v >= 40:
		return "mid"
	default:
		return "lo"
	}
}

type gaugeData struct {
	Value int
	Label string
	Sub   string
	Class string // size modifier, e.g. "sm"
}

// gauge builds the data for the "gauge" template; v is clamped to 0-100.
func gauge(v int, label, sub, class string) gaugeData {
	return gaugeData{Value: min(max(v, 0), 100), Label: label, Sub: sub, Class: class}
}

// dash is the stroke-dasharray that fills v% of a pathLength-100 path.
func dash(v int) string { return fmt.Sprintf("%d 100", min(max(v, 0), 100)) }

func gaugeFuncs() template.FuncMap {
	return template.FuncMap{
		"gauge":     gauge,
		"dash":      dash,
		"level":     level,
		"gaugeArc":  func() string { return gaugeArc },
		"gaugeTick": func() string { return gaugeTick },
		"pctInt":    func(f float64) int { return int(100*clamp01(f) + 0.5) },
	}
}
