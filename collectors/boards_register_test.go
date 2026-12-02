package collectors

import (
	"slices"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestAllSourcesRegistered(t *testing.T) {
	c := testClient()
	for _, name := range []string{"greenhouse", "lever", "ashby", "himalayas", "remotive", "remoteok", "wwr", "hn", "github", "gupy", "jobicy"} {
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
	if !IsDiscoverer("yc") || !IsDiscoverer("a16z") || IsDiscoverer("greenhouse") {
		t.Fatal("IsDiscoverer wrong")
	}
	if got := DiscovererNames(); !slices.Equal(got, []string{"a16z", "yc"}) {
		t.Errorf("DiscovererNames = %v", got)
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

func TestBoardCollectorsHonorBaseURL(t *testing.T) {
	src := func(name string) profile.Source {
		return profile.Source{Name: name, Slugs: []string{"o/r"}, Params: map[string]string{"base_url": " http://mirror.local/ "}}
	}
	for _, name := range []string{"himalayas", "remotive", "remoteok", "wwr", "hn", "github", "gupy", "jobicy"} {
		col, err := Build(src(name), testClient())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := reflectBase(col); got != "http://mirror.local" {
			t.Errorf("%s BaseURL = %q", name, got)
		}
	}
	d, err := BuildDiscoverer(src("yc"), testClient())
	if err != nil {
		t.Fatal(err)
	}
	if got := d.(*YC).BaseURL; got != "http://mirror.local" {
		t.Errorf("yc BaseURL = %q", got)
	}
}

func reflectBase(c Collector) string {
	switch v := c.(type) {
	case *Himalayas:
		return v.BaseURL
	case *Remotive:
		return v.BaseURL
	case *RemoteOK:
		return v.BaseURL
	case *WWR:
		return v.BaseURL
	case *HN:
		return v.BaseURL
	case *GitHubIssues:
		return v.BaseURL
	case *Gupy:
		return v.BaseURL
	case *Jobicy:
		return v.BaseURL
	}
	return ""
}
