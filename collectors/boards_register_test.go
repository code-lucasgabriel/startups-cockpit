package collectors

import (
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestAllSourcesRegistered(t *testing.T) {
	c := testClient()
	for _, name := range []string{"greenhouse", "lever", "ashby", "himalayas", "remotive", "remoteok", "wwr", "hn", "github", "gupy"} {
		col, err := Build(profile.Source{Name: name, Slugs: []string{"backend-br/vagas"}}, c)
		if err != nil {
			t.Errorf("Build(%q): %v", name, err)
			continue
		}
		if col.Name() != name {
			t.Errorf("Build(%q).Name() = %q", name, col.Name())
		}
	}
}

func TestBuildDiscoverer(t *testing.T) {
	if !IsDiscoverer("yc") || IsDiscoverer("greenhouse") {
		t.Fatal("IsDiscoverer wrong")
	}
	d, err := BuildDiscoverer(profile.Source{Name: "yc"}, testClient())
	if err != nil || d.Name() != "yc" {
		t.Fatalf("BuildDiscoverer(yc) = %v, %v", d, err)
	}
	if _, err := BuildDiscoverer(profile.Source{Name: "nope"}, testClient()); err == nil {
		t.Error("unknown discoverer should fail")
	}
	if _, err := BuildDiscoverer(profile.Source{Name: "yc"}, nil); err == nil {
		t.Error("nil client should fail")
	}
}
