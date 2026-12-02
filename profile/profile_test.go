package profile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

func TestLoadExampleProfile(t *testing.T) {
	p, err := LoadProfile(filepath.Join("..", "config", "profile.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Seniority.Current != model.SeniorityJunior {
		t.Errorf("current = %q", p.Seniority.Current)
	}
	if p.Links["github"] == "" {
		t.Error("links not parsed")
	}
	if got := p.SkillLevel("go"); got != 3 {
		t.Errorf("go level = %d", got)
	}
	if got := p.SkillLevel("rust"); got != 0 {
		t.Errorf("rust level = %d", got)
	}
	if got := p.FloorUSDYear(5); got != 36000 {
		t.Errorf("floor = %v, want 36000", got)
	}
	if p.Goals["usd_pay"] != 0.9 || p.TargetFamilies["platform"] != 1.0 {
		t.Errorf("goals/families not parsed: %+v %+v", p.Goals, p.TargetFamilies)
	}
}

func TestFloorFromBRL(t *testing.T) {
	p := &Profile{}
	p.Compensation.Floor = map[string]float64{"BRL_month": 10000}
	if got := p.FloorUSDYear(5); got != 24000 {
		t.Errorf("floor = %v, want 24000", got)
	}
	if got := (&Profile{}).FloorUSDYear(5); got != 0 {
		t.Errorf("empty floor = %v", got)
	}
}

func TestValidate(t *testing.T) {
	cases := map[string]string{
		"bad level":     "skills: {go: {level: 4}}",
		"bad seniority": "seniority: {current: wizard}",
		"bad accept":    "seniority: {accept: [junior, guru]}",
		"bad goal":      "goals: {usd_pay: 1.5}",
		"bad family":    "target_families: {platform: -1}",
	}
	for name, y := range cases {
		if _, err := ParseProfile([]byte(y)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	c, err := LoadConfig(filepath.Join("..", "config", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Weights != DefaultWeights {
		t.Errorf("weights = %+v", c.Weights)
	}
	if c.Decision != DefaultDecisionThresholds {
		t.Errorf("decision = %+v", c.Decision)
	}
	if c.AI.Enabled {
		t.Error("AI must be off by default")
	}
	if usd, ok := c.ToUSD(5000, "BRL"); !ok || usd != 1000 {
		t.Errorf("ToUSD = %v %v", usd, ok)
	}
	if _, ok := c.ToUSD(1, "XYZ"); ok {
		t.Error("unknown currency should fail")
	}
}

func TestLoadConfigMissingFileUsesDefaults(t *testing.T) {
	c, err := LoadConfig(filepath.Join(t.TempDir(), "nope.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Weights != DefaultWeights || c.FX["BRL"] == 0 {
		t.Errorf("defaults not applied: %+v", c)
	}
}

func TestLoadConfigEmptyWeightsFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(path, []byte("db_path: x.db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.DBPath != "x.db" || c.Weights != DefaultWeights || c.Decision != DefaultDecisionThresholds {
		t.Errorf("got %+v", c)
	}
}

func TestLoadConfigDecisionThresholds(t *testing.T) {
	tests := []struct {
		name, yaml string
		want       DecisionThresholds
		wantErr    bool
	}{
		{name: "both", yaml: "decision: {apply_now_fit: 60, apply_fit: 40}\n", want: DecisionThresholds{ApplyNowFit: 60, ApplyFit: 40}},
		{name: "only apply_now keeps default apply", yaml: "decision: {apply_now_fit: 50}\n", want: DecisionThresholds{ApplyNowFit: 50, ApplyFit: 30}},
		{name: "equal", yaml: "decision: {apply_now_fit: 40, apply_fit: 40}\n", want: DecisionThresholds{ApplyNowFit: 40, ApplyFit: 40}},
		{name: "explicit zeros are the defaults", yaml: "decision: {apply_now_fit: 0, apply_fit: 0}\n", want: DefaultDecisionThresholds},
		{name: "apply above apply_now", yaml: "decision: {apply_now_fit: 40, apply_fit: 50}\n", wantErr: true},
		{name: "negative", yaml: "decision: {apply_fit: -1}\n", wantErr: true},
		{name: "above 100", yaml: "decision: {apply_now_fit: 101}\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "c.yaml")
			if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := LoadConfig(path)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("want error, got %+v", c.Decision)
				}
				return
			}
			if err != nil || c.Decision != tt.want {
				t.Errorf("decision = %+v, %v; want %+v", c.Decision, err, tt.want)
			}
		})
	}
}

func TestDecisionThresholdsOrDefault(t *testing.T) {
	if got := (DecisionThresholds{}).OrDefault(); got != DefaultDecisionThresholds {
		t.Errorf("zero value = %+v", got)
	}
	custom := DecisionThresholds{ApplyNowFit: 70}
	if got := custom.OrDefault(); got != custom {
		t.Errorf("custom = %+v", got)
	}
	if err := DefaultDecisionThresholds.Validate(); err != nil {
		t.Error(err)
	}
}

func TestNeedsOnboarding(t *testing.T) {
	example, err := LoadProfile(filepath.Join("..", "config", "profile.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !example.NeedsOnboarding() {
		t.Error("the example profile must ask for onboarding")
	}
	var nilP *Profile
	if !nilP.NeedsOnboarding() || !(&Profile{}).NeedsOnboarding() {
		t.Error("nil and empty profiles must ask for onboarding")
	}
	p := &Profile{Name: "Maria", Skills: map[string]Skill{"go": {Level: 3}}}
	if p.NeedsOnboarding() {
		t.Error("a filled profile must not ask for onboarding")
	}
	p.Skills = nil
	if !p.NeedsOnboarding() {
		t.Error("a profile without skills must ask for onboarding")
	}
}

func TestSaveRoundTrip(t *testing.T) {
	p, err := LoadProfile(filepath.Join("..", "config", "profile.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Maria"
	p.Skills["rust"] = Skill{Level: 1, Years: 0.5}
	path := filepath.Join(t.TempDir(), "profile.yaml")
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Maria" || got.SkillLevel("rust") != 1 || got.SkillLevel("go") != 3 ||
		got.Goals["usd_pay"] != 0.9 || got.FloorUSDYear(5) != 36000 || got.Links["github"] == "" {
		t.Errorf("round trip lost data: %+v", got)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("profile file mode = %v, %v; want 0600 (personal data)", fi.Mode().Perm(), err)
	}
	bad := &Profile{Name: "x", Skills: map[string]Skill{"go": {Level: 9}}}
	if err := Save(path, bad); err == nil {
		t.Error("invalid profile must not be saved")
	}
	if again, _ := LoadProfile(path); again.Name != "Maria" {
		t.Error("a failed save must leave the old file intact")
	}
}
