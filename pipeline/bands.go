package pipeline

import (
	"slices"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Band is the salary distribution, in USD per year, of the collected jobs
// sharing a family, seniority and Brazil eligibility (section 4.9).
type Band struct {
	Family         string
	Seniority      model.Seniority
	BrazilEligible model.Eligibility
	N              int // jobs with salary info in the group
	P25            float64
	P50            float64
	P75            float64
}

// JobSalaryUSDYear returns the single salary figure used for bands: the
// midpoint of min and max when both are set, otherwise whichever is set.
// ok is false when the job has no salary info.
func JobSalaryUSDYear(j model.Job) (float64, bool) {
	lo, hi := float64(j.SalaryMinUSDYear), float64(j.SalaryMaxUSDYear)
	switch {
	case lo > 0 && hi > 0:
		return (lo + hi) / 2, true
	case lo > 0:
		return lo, true
	case hi > 0:
		return hi, true
	}
	return 0, false
}

type bandKey struct {
	family    string
	seniority model.Seniority
	eligible  model.Eligibility
}

// Bands groups jobs with salary info by (family, seniority, brazil_eligible)
// and returns p25/p50/p75 for each group. Jobs without salary are ignored.
// An empty eligibility is treated as unknown. The result is sorted by
// family, seniority rank, then eligibility.
//
// Percentiles use linear interpolation between closest ranks (the
// "inclusive" method, R type 7, same as Excel PERCENTILE.INC and numpy's
// default): for sorted values x[0..n-1] and p in [0,1], h = (n-1)·p and the
// result is x[floor(h)] + (h - floor(h))·(x[floor(h)+1] - x[floor(h)]).
// With one value every percentile is that value.
func Bands(jobs []model.Job) []Band {
	groups := map[bandKey][]float64{}
	for _, j := range jobs {
		v, ok := JobSalaryUSDYear(j)
		if !ok {
			continue
		}
		elig := j.BrazilEligible
		if elig == "" {
			elig = model.EligibleUnknown
		}
		k := bandKey{j.Family, j.Seniority, elig}
		groups[k] = append(groups[k], v)
	}
	out := make([]Band, 0, len(groups))
	for k, vals := range groups {
		slices.Sort(vals)
		out = append(out, Band{
			Family:         k.family,
			Seniority:      k.seniority,
			BrazilEligible: k.eligible,
			N:              len(vals),
			P25:            Percentile(vals, 0.25),
			P50:            Percentile(vals, 0.50),
			P75:            Percentile(vals, 0.75),
		})
	}
	slices.SortFunc(out, func(a, b Band) int {
		if c := strings.Compare(a.Family, b.Family); c != 0 {
			return c
		}
		if c := a.Seniority.Rank() - b.Seniority.Rank(); c != 0 {
			return c
		}
		return strings.Compare(string(a.BrazilEligible), string(b.BrazilEligible))
	})
	return out
}

// Percentile returns the p-th percentile (p in [0,1], clamped) of sorted
// using the interpolation documented on [Bands]. sorted must be ascending.
// Returns 0 for an empty slice.
func Percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	p = min(max(p, 0), 1)
	h := float64(n-1) * p
	i := int(h)
	if i >= n-1 {
		return sorted[n-1]
	}
	return sorted[i] + (h-float64(i))*(sorted[i+1]-sorted[i])
}

// eligibilityPreference is the order BandFor picks bands in: jobs open to
// Brazil first, since that is the market the user can actually reach.
var eligibilityPreference = []model.Eligibility{model.EligibleYes, model.EligibleUnknown, model.EligibleNo}

// BandFor returns the band for a family and seniority, preferring the
// Brazil-eligible group, then unknown, then not eligible. ok is false when
// no band matches.
func BandFor(bands []Band, family string, seniority model.Seniority) (Band, bool) {
	for _, e := range eligibilityPreference {
		for _, b := range bands {
			if b.Family == family && b.Seniority == seniority && b.BrazilEligible == e {
				return b, true
			}
		}
	}
	return Band{}, false
}
