package pipeline

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Learning from dismissals. Reasons become suggestions: concrete, named
// changes to the profile that the user applies or ignores. Nothing here
// changes the profile on its own.

// Suggestion kinds.
const (
	SuggestFamily    = "family"      // lower a target family's weight
	SuggestSeniority = "seniority"   // stop accepting a seniority level
	SuggestAvoid     = "avoid_skill" // add a skill to avoid_skills
)

// Thresholds: how many dismissals with the same reason it takes to suggest
// a change.
const (
	// FamilyLowerAfter "não é minha área" in one family suggest moving it
	// from "quero" to "aceito".
	FamilyLowerAfter = 3
	// FamilyDropAfter of them suggest moving it from "aceito" to "não quero".
	FamilyDropAfter = 5
	// SeniorityDropAfter "sênior demais" or "júnior demais" for one level
	// suggest no longer accepting it.
	SeniorityDropAfter = 2
	// AvoidSkillAfter "stack que não quero" dismissals that name a skill
	// suggest avoiding it: the user said the stack is the problem, so one
	// is enough to offer.
	AvoidSkillAfter = 1
	// StackTopSkills is how many of a job's skills a stack dismissal points
	// at: the first ones listed, which postings put first.
	StackTopSkills = 3
	// strongLevel is the skill level from which a skill is not suggested
	// for avoidance: the person works with it, so it is not the problem.
	strongLevel = 2
)

// accepted is the "aceito" weight of a family.
const accepted = 0.5

// Suggestion is one change to the profile learned from dismissals.
type Suggestion struct {
	ID     string // stable: the same evidence gives the same id
	Kind   string
	Count  int      // dismissals behind it
	JobIDs []string // those dismissals' jobs
	Reason string   // the dismissal reason most behind it

	Family   string  // SuggestFamily
	From, To float64 // SuggestFamily: current and suggested weight

	Seniority model.Seniority // SuggestSeniority

	Skill string // SuggestAvoid
}

// Suggest turns dismissals into suggestions for p, most supported first.
// Suggestions already true of the profile, or whose id is in ignored, are
// left out.
func Suggest(ds []model.Dismissal, p *profile.Profile, ignored map[string]bool) []Suggestion {
	if p == nil {
		p = &profile.Profile{}
	}
	var out []Suggestion
	out = append(out, familySuggestions(ds, p)...)
	out = append(out, senioritySuggestions(ds, p)...)
	out = append(out, avoidSuggestions(ds, p)...)
	out = slices.DeleteFunc(out, func(s Suggestion) bool { return ignored[s.ID] })
	slices.SortStableFunc(out, func(a, b Suggestion) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// tally groups dismissals by a key; an empty key is skipped.
type tally struct {
	keys   []string
	jobs   map[string][]string
	reason map[string]map[string]int
}

func newTally() *tally {
	return &tally{jobs: map[string][]string{}, reason: map[string]map[string]int{}}
}

func (t *tally) add(key string, d model.Dismissal) {
	if key == "" {
		return
	}
	if _, ok := t.jobs[key]; !ok {
		t.keys = append(t.keys, key)
		t.reason[key] = map[string]int{}
	}
	t.jobs[key] = append(t.jobs[key], d.JobID)
	t.reason[key][d.Reason]++
}

// topReason is the most frequent reason under key, ties broken by name.
func (t *tally) topReason(key string) string {
	best, n := "", 0
	for _, r := range slices.Sorted(maps.Keys(t.reason[key])) {
		if t.reason[key][r] > n {
			best, n = r, t.reason[key][r]
		}
	}
	return best
}

func familySuggestions(ds []model.Dismissal, p *profile.Profile) []Suggestion {
	t := newTally()
	for _, d := range ds {
		if d.Reason == model.ReasonArea {
			t.add(d.Family, d)
		}
	}
	wanted := 0
	for _, w := range p.TargetFamilies {
		if w > 0 {
			wanted++
		}
	}
	var out []Suggestion
	for _, fam := range t.keys {
		w, n := p.TargetFamilies[fam], len(t.jobs[fam])
		var to float64
		switch {
		case w > accepted && n >= FamilyLowerAfter:
			to = accepted
		case w > 0 && w <= accepted && n >= FamilyDropAfter && wanted > 1:
			to = 0 // never the last family: the feed would empty
		default:
			continue
		}
		out = append(out, Suggestion{
			ID: "family:" + fam + ":" + strconv.FormatFloat(to, 'f', -1, 64), Kind: SuggestFamily,
			Count: n, JobIDs: t.jobs[fam], Reason: model.ReasonArea, Family: fam, From: w, To: to,
		})
	}
	return out
}

func senioritySuggestions(ds []model.Dismissal, p *profile.Profile) []Suggestion {
	t := newTally()
	for _, d := range ds {
		if d.Reason == model.ReasonTooSenior || d.Reason == model.ReasonTooJunior {
			t.add(string(d.Seniority), d)
		}
	}
	var out []Suggestion
	for _, key := range t.keys {
		s := model.Seniority(key)
		n := len(t.jobs[key])
		// Only a level still accepted, and never the last one.
		if n < SeniorityDropAfter || !slices.Contains(p.Seniority.Accept, s) || len(p.Seniority.Accept) < 2 {
			continue
		}
		out = append(out, Suggestion{
			ID: "seniority:" + key, Kind: SuggestSeniority, Count: n, JobIDs: t.jobs[key],
			Reason: t.topReason(key), Seniority: s,
		})
	}
	return out
}

func avoidSuggestions(ds []model.Dismissal, p *profile.Profile) []Suggestion {
	t := newTally()
	for _, d := range ds {
		if d.Reason != model.ReasonStack {
			continue
		}
		for _, sk := range d.Skills[:min(len(d.Skills), StackTopSkills)] {
			if p.Avoids(sk) || p.SkillLevel(sk) >= strongLevel {
				continue
			}
			t.add(sk, d)
		}
	}
	var out []Suggestion
	for _, sk := range t.keys {
		if n := len(t.jobs[sk]); n >= AvoidSkillAfter {
			out = append(out, Suggestion{
				ID: "avoid:" + sk, Kind: SuggestAvoid, Count: n, JobIDs: t.jobs[sk],
				Reason: model.ReasonStack, Skill: sk,
			})
		}
	}
	return out
}

// ErrStaleSuggestion is returned by Apply when the suggestion no longer
// fits the profile (e.g. it was already applied by hand).
var ErrStaleSuggestion = errors.New("pipeline: suggestion no longer applies")

// Apply returns a copy of p with the suggestion applied; p is not changed.
func Apply(p *profile.Profile, s Suggestion) (*profile.Profile, error) {
	np := *p
	np.TargetFamilies = maps.Clone(p.TargetFamilies)
	np.Seniority.Accept = slices.Clone(p.Seniority.Accept)
	np.AvoidSkills = slices.Clone(p.AvoidSkills)
	switch s.Kind {
	case SuggestFamily:
		if np.TargetFamilies[s.Family] <= s.To {
			return nil, ErrStaleSuggestion
		}
		if s.To <= 0 {
			delete(np.TargetFamilies, s.Family)
		} else {
			np.TargetFamilies[s.Family] = s.To
		}
	case SuggestSeniority:
		i := slices.Index(np.Seniority.Accept, s.Seniority)
		if i < 0 || len(np.Seniority.Accept) < 2 {
			return nil, ErrStaleSuggestion
		}
		np.Seniority.Accept = slices.Delete(np.Seniority.Accept, i, i+1)
	case SuggestAvoid:
		if s.Skill == "" || np.Avoids(s.Skill) {
			return nil, ErrStaleSuggestion
		}
		np.AvoidSkills = append(np.AvoidSkills, s.Skill)
		slices.Sort(np.AvoidSkills)
	default:
		return nil, fmt.Errorf("pipeline: unknown suggestion kind %q", s.Kind)
	}
	return &np, nil
}
