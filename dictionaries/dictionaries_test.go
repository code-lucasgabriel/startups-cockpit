package dictionaries

import (
	"strings"
	"testing"
)

func TestLoadEmbedded(t *testing.T) {
	d, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(d.Skills); n < 80 {
		t.Errorf("only %d canonical skills, want >= 80", n)
	}
	// Canonical names must match how profile.yaml names skills.
	for _, k := range []string{"go", "kubernetes", "postgresql", "kafka", "terraform", "python", "rust", "c++", "c#", "solidity"} {
		if _, ok := d.Skills[k]; !ok {
			t.Errorf("missing canonical skill %q", k)
		}
	}
	if got := d.Skills["go"]; len(got) != 1 || got[0] != "golang" {
		t.Errorf("go synonyms = %v, want [golang]", got)
	}
	if len(d.Families) == 0 || d.Families[0].Family != "platform" {
		t.Errorf("families must start with platform: %+v", d.Families)
	}
	l := d.Locations
	for name, re := range map[string]any{
		"exclude": l.Exclude, "yes": l.Yes, "yes_location": l.YesLocation,
		"yes_description": l.YesDescription, "no": l.No, "no_location": l.NoLocation,
		"negating_suffix": l.NegatingSuffix, "remote_words": l.RemoteWords,
		"onsite_words": l.OnsiteWords,
	} {
		if re == nil {
			t.Errorf("locations %s not compiled", name)
		}
	}
	if !l.Yes.MatchString("Remote (LATAM)") || !l.No.MatchString("US only") {
		t.Error("location patterns do not match basic cases")
	}
	cs := d.Canonicals()
	if len(cs) != len(d.Skills) || cs[0] > cs[len(cs)-1] {
		t.Errorf("Canonicals not sorted: %v", cs[:3])
	}
}

func TestMustLoad(t *testing.T) {
	if MustLoad() == nil {
		t.Fatal("nil dicts")
	}
}

func TestParseErrors(t *testing.T) {
	okSkills := []byte("skills:\n  go: [golang]\n")
	okFam := []byte("families:\n  - family: platform\n    patterns: ['platform']\n")
	okLoc := []byte("yes: ['brazil']\n")
	if _, err := Parse(okSkills, okFam, okLoc); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	cases := []struct {
		name               string
		skills, fam, loc   string
		wantErrSubstring   string
		useDefaultSkills   bool
		useDefaultFamilies bool
		useDefaultLoc      bool
	}{
		{name: "bad skills yaml", skills: "skills: [", wantErrSubstring: "skills.yaml", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "no skills", skills: "skills: {}", wantErrSubstring: "no skills", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "uppercase canonical", skills: "skills:\n  Go: []\n", wantErrSubstring: "lowercase", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "uppercase synonym", skills: "skills:\n  go: [Golang]\n", wantErrSubstring: "lowercase", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "duplicate synonym", skills: "skills:\n  go: [golang]\n  golang2: [golang]\n", wantErrSubstring: "both", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "unknown exact_case", skills: "skills:\n  go: []\nexact_case: [Rust]\n", wantErrSubstring: "exact_case", useDefaultFamilies: true, useDefaultLoc: true},
		{name: "bad families yaml", fam: "families: {", wantErrSubstring: "families.yaml", useDefaultSkills: true, useDefaultLoc: true},
		{name: "empty family", fam: "families:\n  - family: ''\n    patterns: [x]\n", wantErrSubstring: "empty", useDefaultSkills: true, useDefaultLoc: true},
		{name: "bad family regex", fam: "families:\n  - family: x\n    patterns: ['(']\n", wantErrSubstring: "families.yaml: x", useDefaultSkills: true, useDefaultLoc: true},
		{name: "bad locations yaml", loc: "yes: {", wantErrSubstring: "locations.yaml", useDefaultSkills: true, useDefaultFamilies: true},
		{name: "bad location regex", loc: "no: ['(']\n", wantErrSubstring: "locations.yaml: no", useDefaultSkills: true, useDefaultFamilies: true},
		{name: "bad negating suffix", loc: "negating_suffix: '('\n", wantErrSubstring: "negating_suffix", useDefaultSkills: true, useDefaultFamilies: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, f, l := []byte(c.skills), []byte(c.fam), []byte(c.loc)
			if c.useDefaultSkills {
				s = okSkills
			}
			if c.useDefaultFamilies {
				f = okFam
			}
			if c.useDefaultLoc {
				l = okLoc
			}
			_, err := Parse(s, f, l)
			if err == nil || !strings.Contains(err.Error(), c.wantErrSubstring) {
				t.Errorf("err = %v, want containing %q", err, c.wantErrSubstring)
			}
		})
	}
}
