package pipeline

import (
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func job(family string, sen model.Seniority, elig model.Eligibility, lo, hi int) model.Job {
	return model.Job{Family: family, Seniority: sen, BrazilEligible: elig, SalaryMinUSDYear: lo, SalaryMaxUSDYear: hi}
}

func TestJobSalaryUSDYear(t *testing.T) {
	tests := []struct {
		lo, hi int
		want   float64
		ok     bool
	}{
		{100000, 120000, 110000, true},
		{80000, 0, 80000, true},
		{0, 90000, 90000, true},
		{0, 0, 0, false},
	}
	for _, tt := range tests {
		got, ok := JobSalaryUSDYear(model.Job{SalaryMinUSDYear: tt.lo, SalaryMaxUSDYear: tt.hi})
		if got != tt.want || ok != tt.ok {
			t.Errorf("(%d,%d) = %v,%v want %v,%v", tt.lo, tt.hi, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPercentile(t *testing.T) {
	vals := []float64{80, 90, 110, 140}
	tests := []struct {
		p, want float64
	}{
		{0, 80}, {0.25, 87.5}, {0.5, 100}, {0.75, 117.5}, {1, 140},
		{-1, 80}, {2, 140},
	}
	for _, tt := range tests {
		if got := Percentile(vals, tt.p); !approx(got, tt.want) {
			t.Errorf("Percentile(%v) = %v, want %v", tt.p, got, tt.want)
		}
	}
	if Percentile(nil, 0.5) != 0 {
		t.Error("empty should be 0")
	}
	if Percentile([]float64{42}, 0.25) != 42 {
		t.Error("single value")
	}
	// Odd count: p50 is the middle value; p25 interpolates.
	if got := Percentile([]float64{1, 2, 3, 4, 5}, 0.25); got != 2 {
		t.Errorf("odd p25 = %v", got)
	}
}

func TestBands(t *testing.T) {
	jobs := []model.Job{
		job("platform", "mid", "yes", 100000, 120000), // 110k
		job("platform", "mid", "yes", 80000, 0),       // 80k
		job("platform", "mid", "yes", 0, 90000),       // 90k
		job("platform", "mid", "yes", 130000, 150000), // 140k
		job("platform", "mid", "yes", 0, 0),           // no salary: ignored
		job("platform", "mid", "", 70000, 70000),      // empty eligibility → unknown
		job("platform", "junior", "yes", 50000, 0),
		job("backend", "senior", "no", 200000, 0),
	}
	bands := Bands(jobs)
	if len(bands) != 4 {
		t.Fatalf("bands = %+v", bands)
	}
	// Sorted by family, seniority rank, eligibility.
	order := []struct {
		f string
		s model.Seniority
		e model.Eligibility
	}{
		{"backend", "senior", "no"},
		{"platform", "junior", "yes"},
		{"platform", "mid", "unknown"},
		{"platform", "mid", "yes"},
	}
	for i, o := range order {
		if b := bands[i]; b.Family != o.f || b.Seniority != o.s || b.BrazilEligible != o.e {
			t.Errorf("bands[%d] = %+v, want %v", i, b, o)
		}
	}
	pm := bands[3]
	if pm.N != 4 || !approx(pm.P25, 87500) || !approx(pm.P50, 100000) || !approx(pm.P75, 117500) {
		t.Errorf("platform/mid/yes = %+v", pm)
	}
	if u := bands[2]; u.N != 1 || u.P25 != 70000 || u.P50 != 70000 || u.P75 != 70000 {
		t.Errorf("platform/mid/unknown = %+v", u)
	}
	if len(Bands(nil)) != 0 {
		t.Error("nil jobs should give no bands")
	}
}

func TestBandFor(t *testing.T) {
	bands := Bands([]model.Job{
		job("platform", "mid", "no", 300000, 0),
		job("platform", "mid", "unknown", 200000, 0),
		job("platform", "mid", "yes", 100000, 0),
		job("data", "mid", "unknown", 90000, 0),
		job("data", "mid", "no", 150000, 0),
		job("infra", "senior", "no", 180000, 0),
	})
	tests := []struct {
		family string
		sen    model.Seniority
		want   model.Eligibility
		p50    float64
		ok     bool
	}{
		{"platform", "mid", "yes", 100000, true},
		{"data", "mid", "unknown", 90000, true},
		{"infra", "senior", "no", 180000, true},
		{"infra", "mid", "", 0, false},
	}
	for _, tt := range tests {
		b, ok := BandFor(bands, tt.family, tt.sen)
		if ok != tt.ok || b.BrazilEligible != tt.want || b.P50 != tt.p50 {
			t.Errorf("BandFor(%s,%s) = %+v,%v", tt.family, tt.sen, b, ok)
		}
	}
}
