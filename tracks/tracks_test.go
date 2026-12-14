package tracks

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestLoadEmbedded(t *testing.T) {
	all, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{
		model.TrackLiveCoding, model.TrackSystemDesign, model.TrackCodeReview,
		model.TrackScreenings, model.TrackEnglish, model.TrackPositioning,
		model.TrackSTAR, model.TrackNegotiation,
	}
	if len(all) != len(want) {
		t.Fatalf("got %d tracks, want %d: %v", len(all), len(want), IDs(all))
	}
	for _, id := range want {
		tr, ok := all[id]
		if !ok {
			t.Errorf("missing track %q", id)
			continue
		}
		seen := map[string]bool{}
		for _, it := range tr.Items {
			if seen[it.ID] {
				t.Errorf("%s: duplicate item %q", id, it.ID)
			}
			seen[it.ID] = true
		}
	}
	for _, id := range model.LoopTracks {
		if all[id] == nil {
			t.Errorf("loop track %q not defined", id)
		}
	}
}

func TestNeetCode150(t *testing.T) {
	lc, err := Get(model.TrackLiveCoding)
	if err != nil {
		t.Fatal(err)
	}
	// The NeetCode 150 minus the 7 problems behind LeetCode Premium.
	if len(lc.Items) != 143 {
		t.Fatalf("neetcode150 has %d items, want 143", len(lc.Items))
	}
	for _, id := range []string{"encode-and-decode-strings", "walls-and-gates", "graph-valid-tree",
		"number-of-connected-components-in-an-undirected-graph", "alien-dictionary", "meeting-rooms", "meeting-rooms-ii"} {
		if _, ok := lc.Item(id); ok {
			t.Errorf("%s needs LeetCode Premium and should not be listed", id)
		}
	}
	if !lc.Spaced {
		t.Error("live coding must use spaced repetition")
	}
	count := map[string]int{}
	groups := map[string]bool{}
	for _, it := range lc.Items {
		if !knownDifficulties[it.Difficulty] {
			t.Errorf("%s: invalid difficulty %q", it.ID, it.Difficulty)
		}
		count[it.Difficulty]++
		if it.Group == "" {
			t.Errorf("%s: missing group", it.ID)
		}
		groups[it.Group] = true
		if it.URL != "https://leetcode.com/problems/"+it.ID+"/" {
			t.Errorf("%s: unexpected url %q", it.ID, it.URL)
		}
	}
	if len(groups) != 18 {
		t.Errorf("got %d groups, want 18", len(groups))
	}
	if count[DifficultyEasy] == 0 || count[DifficultyMedium] == 0 || count[DifficultyHard] == 0 {
		t.Errorf("difficulty spread looks wrong: %v", count)
	}
}

func TestSpacedFlags(t *testing.T) {
	all, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for id, tr := range all {
		want := id == model.TrackLiveCoding || id == model.TrackSystemDesign
		if tr.Spaced != want {
			t.Errorf("%s: spaced = %v, want %v", id, tr.Spaced, want)
		}
	}
}

func TestGetUnknown(t *testing.T) {
	if _, err := Get("nope"); err == nil {
		t.Fatal("want error for unknown track")
	}
}

func TestItemLookup(t *testing.T) {
	sd, err := Get(model.TrackSystemDesign)
	if err != nil {
		t.Fatal(err)
	}
	if it, ok := sd.Item("rate-limiter"); !ok || it.Title == "" {
		t.Errorf("rate-limiter not found: %+v", it)
	}
	if _, ok := sd.Item("missing"); ok {
		t.Error("found missing item")
	}
}

func TestLoadReturnsFreshValues(t *testing.T) {
	a, _ := Load()
	a[model.TrackSTAR].Items = nil
	b, _ := Load()
	if len(b[model.TrackSTAR].Items) == 0 {
		t.Fatal("Load shares state between calls")
	}
}

const validYAML = `
id: star
name: STAR
stage: preparar
evidence: x
items:
  - {id: a, title: A}
`

func TestLoadFSErrors(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"bad yaml", map[string]string{"a.yaml": "id: [\n"}, "a.yaml"},
		{"unknown id", map[string]string{"a.yaml": strings.Replace(validYAML, "id: star", "id: cooking", 1)}, "unknown track id"},
		{"no name", map[string]string{"a.yaml": strings.Replace(validYAML, "name: STAR", "", 1)}, "missing name"},
		{"bad stage", map[string]string{"a.yaml": strings.Replace(validYAML, "preparar", "later", 1)}, "invalid stage"},
		{"no evidence", map[string]string{"a.yaml": strings.Replace(validYAML, "evidence: x", "", 1)}, "missing evidence"},
		{"bad resource", map[string]string{"a.yaml": validYAML + "resources:\n  - {name: R, url: \"http://x\"}\n"}, "invalid resource"},
		{"no items", map[string]string{"a.yaml": strings.Replace(validYAML, "  - {id: a, title: A}\n", "", 1)}, "no items"},
		{"item no title", map[string]string{"a.yaml": validYAML + "  - {id: b}\n"}, "missing id or title"},
		{"dup item", map[string]string{"a.yaml": validYAML + "  - {id: a, title: B}\n"}, "duplicate item"},
		{"bad difficulty", map[string]string{"a.yaml": validYAML + "  - {id: b, title: B, difficulty: brutal}\n"}, "invalid difficulty"},
		{"live coding no difficulty", map[string]string{"a.yaml": strings.Replace(validYAML, "id: star", "id: live_coding", 1)}, "missing difficulty"},
		{"bad item url", map[string]string{"a.yaml": validYAML + "  - {id: b, title: B, url: \"/local\"}\n"}, "invalid url"},
		{"dup track", map[string]string{"a.yaml": validYAML, "b.yaml": validYAML}, "duplicate track id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for name, body := range tc.files {
				fsys[name] = &fstest.MapFile{Data: []byte(body)}
			}
			_, err := loadFS(fsys)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestLoadFSValid(t *testing.T) {
	got, err := loadFS(fstest.MapFS{"a.yaml": {Data: []byte(validYAML)}})
	if err != nil {
		t.Fatal(err)
	}
	if got[model.TrackSTAR] == nil || len(got[model.TrackSTAR].Items) != 1 {
		t.Fatalf("unexpected result: %+v", got)
	}
}
