// Package dictionaries holds the rule data used by the normalizer: skill
// synonyms, job family patterns and location eligibility patterns. The YAML
// files are embedded in the binary, so the normalizer needs no files at
// runtime.
package dictionaries

import (
	"embed"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed skills.yaml families.yaml locations.yaml
var files embed.FS

// Dicts is the parsed and compiled content of every dictionary.
type Dicts struct {
	// Skills maps a canonical skill name to its synonyms (lowercase).
	Skills map[string][]string
	// ExactCase lists bare words that only match when written exactly like
	// this (e.g. "React"), because in lowercase they are English words.
	ExactCase []string
	// Families are tried in order; the first match wins.
	Families []FamilyRule
	// Locations are the eligibility patterns.
	Locations Locations
}

// FamilyRule maps title patterns to a job family.
type FamilyRule struct {
	Family   string
	Patterns []string
	Re       *regexp.Regexp // all patterns, case-insensitive
}

// Locations holds the compiled eligibility patterns. See locations.yaml for
// the meaning and evaluation order of each list. Each field is a single
// case-insensitive alternation of the list, or nil when the list is empty.
type Locations struct {
	Exclude        *regexp.Regexp
	Yes            *regexp.Regexp
	YesLocation    *regexp.Regexp
	YesDescription *regexp.Regexp
	No             *regexp.Regexp
	NoLocation     *regexp.Regexp
	NegatingSuffix *regexp.Regexp
	RemoteWords    *regexp.Regexp
	OnsiteWords    *regexp.Regexp
}

type skillsFile struct {
	Skills    map[string][]string `yaml:"skills"`
	ExactCase []string            `yaml:"exact_case"`
}

type familiesFile struct {
	Families []struct {
		Family   string   `yaml:"family"`
		Patterns []string `yaml:"patterns"`
	} `yaml:"families"`
}

type locationsFile struct {
	Exclude        []string `yaml:"exclude"`
	Yes            []string `yaml:"yes"`
	YesLocation    []string `yaml:"yes_location"`
	YesDescription []string `yaml:"yes_description"`
	No             []string `yaml:"no"`
	NoLocation     []string `yaml:"no_location"`
	NegatingSuffix string   `yaml:"negating_suffix"`
	RemoteWords    []string `yaml:"remote_words"`
	OnsiteWords    []string `yaml:"onsite_words"`
}

// Load parses the embedded dictionaries.
func Load() (*Dicts, error) {
	skills, err := files.ReadFile("skills.yaml")
	if err != nil {
		return nil, err
	}
	families, err := files.ReadFile("families.yaml")
	if err != nil {
		return nil, err
	}
	locations, err := files.ReadFile("locations.yaml")
	if err != nil {
		return nil, err
	}
	return Parse(skills, families, locations)
}

// MustLoad is Load that panics on error. The embedded files are covered by
// tests, so this only fails on a broken build.
func MustLoad() *Dicts {
	d, err := Load()
	if err != nil {
		panic(err)
	}
	return d
}

// Parse builds Dicts from the raw YAML of each file. It is exported so tests
// and tools can try modified dictionaries.
func Parse(skillsYAML, familiesYAML, locationsYAML []byte) (*Dicts, error) {
	var sf skillsFile
	if err := yaml.Unmarshal(skillsYAML, &sf); err != nil {
		return nil, fmt.Errorf("skills.yaml: %w", err)
	}
	if len(sf.Skills) == 0 {
		return nil, fmt.Errorf("skills.yaml: no skills")
	}
	d := &Dicts{Skills: make(map[string][]string, len(sf.Skills)), ExactCase: sf.ExactCase}
	owner := map[string]string{} // lowercase term -> canonical, to catch duplicates
	for canon, syns := range sf.Skills {
		if canon == "" || canon != strings.ToLower(canon) {
			return nil, fmt.Errorf("skills.yaml: canonical %q must be lowercase", canon)
		}
		terms := append([]string{canon}, syns...)
		for _, t := range terms {
			if t == "" || t != strings.ToLower(t) {
				return nil, fmt.Errorf("skills.yaml: %s: synonym %q must be lowercase and non-empty", canon, t)
			}
			if o, ok := owner[t]; ok && o != canon {
				return nil, fmt.Errorf("skills.yaml: %q is listed under both %s and %s", t, o, canon)
			}
			owner[t] = canon
		}
		d.Skills[canon] = append([]string(nil), syns...)
	}
	for _, e := range sf.ExactCase {
		if _, ok := owner[strings.ToLower(e)]; !ok {
			return nil, fmt.Errorf("skills.yaml: exact_case %q is not a skill or synonym", e)
		}
	}

	var ff familiesFile
	if err := yaml.Unmarshal(familiesYAML, &ff); err != nil {
		return nil, fmt.Errorf("families.yaml: %w", err)
	}
	for _, f := range ff.Families {
		if f.Family == "" || len(f.Patterns) == 0 {
			return nil, fmt.Errorf("families.yaml: rule with empty family or patterns")
		}
		re, err := compile(f.Patterns)
		if err != nil {
			return nil, fmt.Errorf("families.yaml: %s: %w", f.Family, err)
		}
		d.Families = append(d.Families, FamilyRule{Family: f.Family, Patterns: f.Patterns, Re: re})
	}

	var lf locationsFile
	if err := yaml.Unmarshal(locationsYAML, &lf); err != nil {
		return nil, fmt.Errorf("locations.yaml: %w", err)
	}
	lists := []struct {
		name string
		src  []string
		dst  **regexp.Regexp
	}{
		{"exclude", lf.Exclude, &d.Locations.Exclude},
		{"yes", lf.Yes, &d.Locations.Yes},
		{"yes_location", lf.YesLocation, &d.Locations.YesLocation},
		{"yes_description", lf.YesDescription, &d.Locations.YesDescription},
		{"no", lf.No, &d.Locations.No},
		{"no_location", lf.NoLocation, &d.Locations.NoLocation},
		{"remote_words", lf.RemoteWords, &d.Locations.RemoteWords},
		{"onsite_words", lf.OnsiteWords, &d.Locations.OnsiteWords},
	}
	for _, l := range lists {
		re, err := compile(l.src)
		if err != nil {
			return nil, fmt.Errorf("locations.yaml: %s: %w", l.name, err)
		}
		*l.dst = re
	}
	if lf.NegatingSuffix != "" {
		re, err := compile([]string{lf.NegatingSuffix})
		if err != nil {
			return nil, fmt.Errorf("locations.yaml: negating_suffix: %w", err)
		}
		d.Locations.NegatingSuffix = re
	}
	return d, nil
}

// compile joins patterns into one case-insensitive alternation. An empty
// list returns nil.
func compile(patterns []string) (*regexp.Regexp, error) {
	if len(patterns) == 0 {
		return nil, nil
	}
	parts := make([]string, len(patterns))
	for i, p := range patterns {
		if _, err := regexp.Compile(p); err != nil {
			return nil, err
		}
		parts[i] = "(?:" + p + ")"
	}
	return regexp.Compile("(?i)" + strings.Join(parts, "|"))
}

// Canonicals returns the canonical skill names, sorted.
func (d *Dicts) Canonicals() []string {
	out := make([]string, 0, len(d.Skills))
	for k := range d.Skills {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
