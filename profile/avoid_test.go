package profile

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestAvoidSkillsRoundTrip(t *testing.T) {
	p, err := ParseProfile([]byte("name: Ana\navoid_skills: [java, PHP]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !p.Avoids("Java") || !p.Avoids("php") || p.Avoids("go") {
		t.Errorf("avoids = %v", p.AvoidSkills)
	}
	path := filepath.Join(t.TempDir(), "profile.yaml")
	if err := Save(path, p); err != nil {
		t.Fatal(err)
	}
	back, err := LoadProfile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.AvoidSkills, []string{"java", "PHP"}) {
		t.Errorf("after save = %v", back.AvoidSkills)
	}
}
