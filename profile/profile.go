// Package profile loads the user's profile.yaml and the app's config.yaml.
package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Skill is the user's level (0-3) and years in one skill.
type Skill struct {
	Level int     `yaml:"level"`
	Years float64 `yaml:"years"`
}

// Profile is the structured profile that drives the score.
type Profile struct {
	Name  string            `yaml:"name"`
	Links map[string]string `yaml:"links"` // e.g. linkedin, github, cv, portfolio
	// YearsExperience is the person's total years working in tech. Jobs that
	// ask for much more are filtered out; 0 means not informed.
	YearsExperience float64 `yaml:"years_experience,omitempty"`
	Location        struct {
		Country        string  `yaml:"country"`
		Timezone       string  `yaml:"timezone"`
		MaxTZDiffHours float64 `yaml:"max_tz_diff_hours"`
	} `yaml:"location"`
	Seniority struct {
		Current model.Seniority   `yaml:"current"`
		Accept  []model.Seniority `yaml:"accept"`
	} `yaml:"seniority"`
	Compensation struct {
		Currencies []string           `yaml:"currencies"`
		Floor      map[string]float64 `yaml:"floor"` // e.g. USD_month: 3000, BRL_month: 9000
		Contracts  []string           `yaml:"contracts"`
	} `yaml:"compensation"`
	TargetFamilies map[string]float64 `yaml:"target_families"`
	Goals          map[string]float64 `yaml:"goals"`
	Skills         map[string]Skill   `yaml:"skills"`
	// AvoidSkills are skills the person does not want to work with
	// (canonical names). Jobs that ask for them lose fit.
	AvoidSkills []string `yaml:"avoid_skills,omitempty"`
	Companies   struct {
		Favorite []string `yaml:"favorite"`
		Blocked  []string `yaml:"blocked"`
	} `yaml:"companies"`
}

// SkillLevel returns the user's level in a canonical skill, 0 if absent.
func (p *Profile) SkillLevel(canonical string) int {
	if s, ok := p.Skills[canonical]; ok {
		return s.Level
	}
	return 0
}

// Avoids reports whether the person avoids a skill, ignoring case.
func (p *Profile) Avoids(skill string) bool {
	for _, a := range p.AvoidSkills {
		if strings.EqualFold(a, skill) {
			return true
		}
	}
	return false
}

// FloorUSDYear returns the salary floor in USD per year. It uses USD_month
// when set, otherwise converts BRL_month with brlPerUSD. Zero means no floor.
func (p *Profile) FloorUSDYear(brlPerUSD float64) float64 {
	if v, ok := p.Compensation.Floor["USD_month"]; ok && v > 0 {
		return v * 12
	}
	if v, ok := p.Compensation.Floor["USD_year"]; ok && v > 0 {
		return v
	}
	if v, ok := p.Compensation.Floor["BRL_month"]; ok && v > 0 && brlPerUSD > 0 {
		return v * 12 / brlPerUSD
	}
	return 0
}

// Weights are the fit component weights. They should sum to 1.
type Weights struct {
	Skills       float64 `yaml:"skills"`
	Family       float64 `yaml:"family"`
	Goals        float64 `yaml:"goals"`
	Seniority    float64 `yaml:"seniority"`
	Compensation float64 `yaml:"compensation"`
}

// DefaultWeights are the weights from section 8 of the plan.
var DefaultWeights = Weights{Skills: 0.40, Family: 0.20, Goals: 0.20, Seniority: 0.10, Compensation: 0.10}

// Source configures one collector.
type Source struct {
	Name    string            `yaml:"name"`            // collector name, e.g. "greenhouse"
	Enabled bool              `yaml:"enabled"`         // off by default
	Every   string            `yaml:"every,omitempty"` // Go duration, e.g. "6h"
	Slugs   []string          `yaml:"slugs,omitempty"` // board tokens for ATS collectors
	Params  map[string]string `yaml:"params,omitempty"`
}

// Config is config.yaml.
type Config struct {
	DBPath    string             `yaml:"db_path"`
	UserAgent string             `yaml:"user_agent"`
	Weights   Weights            `yaml:"weights"`
	FX        map[string]float64 `yaml:"fx"` // units of currency per 1 USD, e.g. BRL: 5.0, EUR: 0.92
	Sources   []Source           `yaml:"sources"`
	AI        struct {
		Enabled  bool   `yaml:"enabled"`
		Provider string `yaml:"provider"`
		Model    string `yaml:"model"`
		APIKey   string `yaml:"api_key"`
	} `yaml:"ai"`
	Notify struct {
		Email    string `yaml:"email,omitempty"`
		Telegram struct {
			Token  string `yaml:"token,omitempty"`
			ChatID string `yaml:"chat_id,omitempty"`
		} `yaml:"telegram"`
	} `yaml:"notify"`
}

// DefaultConfig returns a config usable with no file at all.
func DefaultConfig() Config {
	return Config{
		DBPath:    "cockpit.db",
		UserAgent: "startups-cockpit/0.1 (personal job search tool)",
		Weights:   DefaultWeights,
		FX:        map[string]float64{"USD": 1, "BRL": 5.0, "EUR": 0.92},
	}
}

// LoadProfile reads and validates a profile.yaml.
func LoadProfile(path string) (*Profile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseProfile(b)
}

// ParseProfile parses and validates profile YAML.
func ParseProfile(b []byte) (*Profile, error) {
	var p Profile
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// Validate checks ranges and enums.
func (p *Profile) Validate() error {
	if p.Seniority.Current != "" && p.Seniority.Current.Rank() < 0 {
		return fmt.Errorf("profile: unknown seniority.current %q", p.Seniority.Current)
	}
	for _, s := range p.Seniority.Accept {
		if s.Rank() < 0 {
			return fmt.Errorf("profile: unknown seniority in accept: %q", s)
		}
	}
	for name, s := range p.Skills {
		if s.Level < 0 || s.Level > 3 {
			return fmt.Errorf("profile: skill %q level %d out of range 0-3", name, s.Level)
		}
	}
	for name, w := range p.Goals {
		if w < 0 || w > 1 {
			return fmt.Errorf("profile: goal %q weight %v out of range 0-1", name, w)
		}
	}
	for name, w := range p.TargetFamilies {
		if w < 0 || w > 1 {
			return fmt.Errorf("profile: family %q weight %v out of range 0-1", name, w)
		}
	}
	return nil
}

// LoadConfig reads config.yaml on top of DefaultConfig. A missing file
// returns the defaults.
func LoadConfig(path string) (Config, error) {
	c := DefaultConfig()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("config: %w", err)
	}
	if c.Weights == (Weights{}) {
		c.Weights = DefaultWeights
	}
	return c, nil
}

// ToUSD converts amount in currency to USD using c.FX. Unknown currency
// returns ok=false.
func (c Config) ToUSD(amount float64, currency string) (float64, bool) {
	rate, ok := c.FX[currency]
	if !ok || rate <= 0 {
		return 0, false
	}
	return amount / rate, true
}

// ExampleName is the placeholder name in config/profile.example.yaml.
const ExampleName = "Seu Nome"

// NeedsOnboarding reports whether the profile is still empty or still the
// example `cockpit init` copied: scoring against it would rank jobs for
// someone else, so the app asks for the CV and goals first.
func (p *Profile) NeedsOnboarding() bool {
	if p == nil {
		return true
	}
	name := strings.TrimSpace(p.Name)
	return name == "" || name == ExampleName || len(p.Skills) == 0
}

// Save validates p and writes it to path as YAML, atomically (a temp file
// renamed over the old one), so a crash never leaves half a profile.
func Save(path string, p *Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	b, err := yaml.Marshal(p)
	if err != nil {
		return fmt.Errorf("profile: encode: %w", err)
	}
	header := []byte("# Gerado pelo cockpit (página Perfil). Pode editar à mão.\n")
	tmp, err := os.CreateTemp(filepath.Dir(path), ".profile-*.yaml")
	if err != nil {
		return fmt.Errorf("profile: save: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(header, b...)); err != nil {
		tmp.Close()
		return fmt.Errorf("profile: save: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("profile: save: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("profile: save: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("profile: save: %w", err)
	}
	return nil
}
