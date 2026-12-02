package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func learnProfile() *profile.Profile {
	p := &profile.Profile{
		TargetFamilies: map[string]float64{model.FamilyBackend: 1, model.FamilyPlatform: 1, model.FamilyData: 0.5},
		Skills:         map[string]profile.Skill{"go": {Level: 3}, "java": {Level: 1}},
	}
	p.Seniority.Current = model.SeniorityMid
	p.Seniority.Accept = []model.Seniority{model.SeniorityMid, model.SenioritySenior}
	return p
}

func dismissals(n int, reason string, fill func(*model.Dismissal)) []model.Dismissal {
	var out []model.Dismissal
	for i := range n {
		d := model.Dismissal{JobID: fmt.Sprintf("%s-%d", reason, i), Reason: reason, At: time.Unix(int64(i), 0)}
		fill(&d)
		out = append(out, d)
	}
	return out
}

func ids(ss []Suggestion) []string {
	var out []string
	for _, s := range ss {
		out = append(out, s.ID)
	}
	return out
}

func TestSuggestFamilyThresholds(t *testing.T) {
	p := learnProfile()
	backend := func(d *model.Dismissal) { d.Family = model.FamilyBackend }
	if got := Suggest(dismissals(FamilyLowerAfter-1, model.ReasonArea, backend), p, nil); len(got) != 0 {
		t.Fatalf("below threshold: %v", ids(got))
	}
	ds := dismissals(FamilyLowerAfter, model.ReasonArea, backend)
	got := Suggest(ds, p, nil)
	if len(got) != 1 || got[0].ID != "family:backend:0.5" || got[0].From != 1 || got[0].To != 0.5 || got[0].Count != 3 {
		t.Fatalf("suggestions = %+v", got)
	}
	np, err := Apply(p, got[0])
	if err != nil {
		t.Fatal(err)
	}
	if np.TargetFamilies[model.FamilyBackend] != 0.5 || p.TargetFamilies[model.FamilyBackend] != 1 {
		t.Errorf("apply: new %v, old %v (old must not change)", np.TargetFamilies, p.TargetFamilies)
	}
	// Applied: no longer suggested; more evidence suggests dropping it.
	if got := Suggest(ds, np, nil); len(got) != 0 {
		t.Errorf("after apply: %v", ids(got))
	}
	more := dismissals(FamilyDropAfter, model.ReasonArea, backend)
	got = Suggest(more, np, nil)
	if len(got) != 1 || got[0].ID != "family:backend:0" {
		t.Fatalf("drop = %v", ids(got))
	}
	np2, err := Apply(np, got[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := np2.TargetFamilies[model.FamilyBackend]; ok {
		t.Errorf("dropped family still there: %v", np2.TargetFamilies)
	}
	if _, err := Apply(np2, got[0]); !errors.Is(err, ErrStaleSuggestion) {
		t.Errorf("applying twice = %v, want stale", err)
	}
	// Never the last wanted family.
	solo := learnProfile()
	solo.TargetFamilies = map[string]float64{model.FamilyBackend: 0.5}
	if got := Suggest(more, solo, nil); len(got) != 0 {
		t.Errorf("last family: %v", ids(got))
	}
	// Ignored suggestions are left out.
	if got := Suggest(ds, p, map[string]bool{"family:backend:0.5": true}); len(got) != 0 {
		t.Errorf("ignored: %v", ids(got))
	}
}

func TestSuggestSeniority(t *testing.T) {
	p := learnProfile()
	senior := func(d *model.Dismissal) { d.Seniority = model.SenioritySenior }
	ds := append(dismissals(1, model.ReasonTooSenior, senior), dismissals(1, model.ReasonOther, senior)...)
	if got := Suggest(ds, p, nil); len(got) != 0 {
		t.Fatalf("one too-senior: %v", ids(got))
	}
	ds = dismissals(SeniorityDropAfter, model.ReasonTooSenior, senior)
	got := Suggest(ds, p, nil)
	if len(got) != 1 || got[0].ID != "seniority:senior" || got[0].Reason != model.ReasonTooSenior {
		t.Fatalf("suggestions = %+v", got)
	}
	np, err := Apply(p, got[0])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(np.Seniority.Accept, []model.Seniority{model.SeniorityMid}) || len(p.Seniority.Accept) != 2 {
		t.Errorf("accept = %v (old %v)", np.Seniority.Accept, p.Seniority.Accept)
	}
	if got := Suggest(ds, np, nil); len(got) != 0 {
		t.Errorf("after apply: %v", ids(got))
	}
	// Unknown seniority teaches nothing.
	if got := Suggest(dismissals(5, model.ReasonTooJunior, func(*model.Dismissal) {}), p, nil); len(got) != 0 {
		t.Errorf("no seniority: %v", ids(got))
	}
}

func TestSuggestAvoidSkills(t *testing.T) {
	p := learnProfile()
	ds := []model.Dismissal{
		{JobID: "a", Reason: model.ReasonStack, Skills: []string{"java", "go", "spring", "kafka"}},
		{JobID: "b", Reason: model.ReasonStack, Skills: []string{"spring"}},
		{JobID: "c", Reason: model.ReasonArea, Skills: []string{"php"}},
	}
	got := Suggest(ds, p, nil)
	// go is a strong skill; kafka is past the top 3; php was not a stack reason.
	if want := []string{"avoid:spring", "avoid:java"}; !slices.Equal(ids(got), want) {
		t.Fatalf("suggestions = %v, want %v", ids(got), want)
	}
	if got[0].Count != 2 || !slices.Equal(got[0].JobIDs, []string{"a", "b"}) {
		t.Errorf("spring = %+v", got[0])
	}
	np, err := Apply(p, got[0])
	if err != nil {
		t.Fatal(err)
	}
	if !np.Avoids("spring") || p.Avoids("spring") {
		t.Errorf("avoid = %v (old %v)", np.AvoidSkills, p.AvoidSkills)
	}
	if got := Suggest(ds, np, nil); !slices.Equal(ids(got), []string{"avoid:java"}) {
		t.Errorf("after apply = %v", ids(got))
	}
	if _, err := Apply(p, Suggestion{Kind: "bogus"}); err == nil {
		t.Error("unknown kind must fail")
	}
}
