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
	if c.DBPath != "x.db" || c.Weights != DefaultWeights {
		t.Errorf("got %+v", c)
	}
}
