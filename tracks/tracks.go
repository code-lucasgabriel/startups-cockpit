// Package tracks holds the preparation tracks (live coding, system design,
// STAR stories, ...), the evidence rule of each one, the spaced-repetition
// schedule and the progress that feeds the readiness score.
//
// Track definitions are YAML files embedded in the binary. They carry only
// structure, names and external links: no course material is copied (P6).
package tracks

import (
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

//go:embed *.yaml
var embedded embed.FS

// Stages a track belongs to.
const (
	StagePrepare   = "preparar"
	StageInterview = "entrevistar"
	StageClose     = "fechar"
)

// Difficulties of a live coding item.
const (
	DifficultyEasy   = "easy"
	DifficultyMedium = "medium"
	DifficultyHard   = "hard"
)

// Resource is an external link that helps with a track.
type Resource struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// Item is one unit of practice inside a track.
type Item struct {
	ID         string `yaml:"id"`
	Title      string `yaml:"title"`
	Difficulty string `yaml:"difficulty,omitempty"` // easy | medium | hard
	Group      string `yaml:"group,omitempty"`      // e.g. "Arrays & Hashing"
	URL        string `yaml:"url,omitempty"`
}

// Track is a preparation track with fixed items and an evidence rule.
type Track struct {
	ID        string     `yaml:"id"`
	Name      string     `yaml:"name"`
	Stage     string     `yaml:"stage"`
	Spaced    bool       `yaml:"spaced"`   // items are reviewed at 1, 3, 7, 14, 30 days
	Evidence  string     `yaml:"evidence"` // human description of what counts
	Note      string     `yaml:"note,omitempty"`
	Resources []Resource `yaml:"resources,omitempty"`
	Items     []Item     `yaml:"items"`
}

// Item returns the item with the given id.
func (t *Track) Item(id string) (Item, bool) {
	for _, it := range t.Items {
		if it.ID == id {
			return it, true
		}
	}
	return Item{}, false
}

var knownTracks = map[string]bool{
	model.TrackLiveCoding:   true,
	model.TrackSystemDesign: true,
	model.TrackCodeReview:   true,
	model.TrackScreenings:   true,
	model.TrackEnglish:      true,
	model.TrackPositioning:  true,
	model.TrackSTAR:         true,
	model.TrackNegotiation:  true,
}

var knownStages = map[string]bool{StagePrepare: true, StageInterview: true, StageClose: true}

var knownDifficulties = map[string]bool{DifficultyEasy: true, DifficultyMedium: true, DifficultyHard: true}

// Load parses and validates every embedded track, keyed by track id.
// Each call returns fresh values, so callers may modify them.
func Load() (map[string]*Track, error) {
	return loadFS(embedded)
}

// Get returns one embedded track by id.
func Get(id string) (*Track, error) {
	all, err := Load()
	if err != nil {
		return nil, err
	}
	t, ok := all[id]
	if !ok {
		return nil, fmt.Errorf("tracks: unknown track %q", id)
	}
	return t, nil
}

// IDs returns the ids of the tracks in m, sorted.
func IDs(m map[string]*Track) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func loadFS(fsys fs.FS) (map[string]*Track, error) {
	names, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, err
	}
	out := make(map[string]*Track, len(names))
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		var t Track
		if err := yaml.Unmarshal(data, &t); err != nil {
			return nil, fmt.Errorf("tracks: %s: %w", path.Base(name), err)
		}
		if err := validate(&t); err != nil {
			return nil, fmt.Errorf("tracks: %s: %w", path.Base(name), err)
		}
		if _, dup := out[t.ID]; dup {
			return nil, fmt.Errorf("tracks: %s: duplicate track id %q", path.Base(name), t.ID)
		}
		out[t.ID] = &t
	}
	return out, nil
}

func validate(t *Track) error {
	if !knownTracks[t.ID] {
		return fmt.Errorf("unknown track id %q", t.ID)
	}
	if t.Name == "" {
		return fmt.Errorf("track %q: missing name", t.ID)
	}
	if !knownStages[t.Stage] {
		return fmt.Errorf("track %q: invalid stage %q", t.ID, t.Stage)
	}
	if t.Evidence == "" {
		return fmt.Errorf("track %q: missing evidence rule", t.ID)
	}
	for _, r := range t.Resources {
		if r.Name == "" || !isExternalURL(r.URL) {
			return fmt.Errorf("track %q: invalid resource %q (%q)", t.ID, r.Name, r.URL)
		}
	}
	if len(t.Items) == 0 {
		return fmt.Errorf("track %q: no items", t.ID)
	}
	seen := make(map[string]bool, len(t.Items))
	for _, it := range t.Items {
		if it.ID == "" || it.Title == "" {
			return fmt.Errorf("track %q: item %q: missing id or title", t.ID, it.ID)
		}
		if seen[it.ID] {
			return fmt.Errorf("track %q: duplicate item id %q", t.ID, it.ID)
		}
		seen[it.ID] = true
		if it.Difficulty != "" && !knownDifficulties[it.Difficulty] {
			return fmt.Errorf("track %q: item %q: invalid difficulty %q", t.ID, it.ID, it.Difficulty)
		}
		if t.ID == model.TrackLiveCoding && it.Difficulty == "" {
			return fmt.Errorf("track %q: item %q: missing difficulty", t.ID, it.ID)
		}
		if it.URL != "" && !isExternalURL(it.URL) {
			return fmt.Errorf("track %q: item %q: invalid url %q", t.ID, it.ID, it.URL)
		}
	}
	return nil
}

func isExternalURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}
