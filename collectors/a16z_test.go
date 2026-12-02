package collectors

import (
	"context"
	"reflect"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewA16Z(t *testing.T) {
	if _, err := NewA16Z(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	d, err := NewA16Z(profile.Source{}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	if a := d.(*A16Z); a.Name() != "a16z" || a.BaseURL != "https://jobs.a16z.com" || a.MinJobs != 1 || a.Markets != nil {
		t.Errorf("got %+v", a)
	}
	d, _ = NewA16Z(profile.Source{Params: map[string]string{"market": " Infra,FINTECH ", "min_jobs": "3"}}, testClient())
	if a := d.(*A16Z); a.MinJobs != 3 || !reflect.DeepEqual(a.Markets, []string{"infra", "fintech"}) {
		t.Errorf("got %+v", a)
	}
}

// The fixture splits the companies array across two payload chunks, as the
// real page does, and puts escaped quotes and accents inside it.
func TestA16ZDiscover(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/companies": "a16z/companies.html"})
	a := &A16Z{Client: testClient(), BaseURL: srv.URL, MinJobs: 1}
	got, err := a.Discover(context.Background())
	if err != nil {
		t.Fatalf("err=%v requests=%v", err, seen())
	}
	want := []model.Company{
		{
			ID: "lambda-infra", Name: "Lambda Infra", Domain: "lambdainfra.example.com", Source: "a16z",
			Tags: []string{"a16z", "series a", "infra", "enterprise", "hq:BR"},
		},
		{ID: "mu-bio", Name: "Mu Bio", Domain: "mubio.example.com", Source: "a16z", Tags: []string{"a16z", "seed", "bio + health"}},
		{ID: "nu-games", Name: "Nu Games", Source: "a16z", Tags: []string{"a16z", "series b", "games"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestA16ZDiscoverFiltered(t *testing.T) {
	srv, _ := boardServer(t, map[string]string{"/companies": "a16z/companies.html"})
	tests := []struct {
		name string
		a    A16Z
		want []string
	}{
		{name: "market", a: A16Z{Markets: []string{"enterprise", "games"}, MinJobs: 1}, want: []string{"lambda-infra", "nu-games"}},
		{name: "market no match", a: A16Z{Markets: []string{"crypto"}, MinJobs: 1}},
		{name: "min jobs", a: A16Z{MinJobs: 2}, want: []string{"lambda-infra", "mu-bio"}},
		{name: "min jobs zero keeps closed", a: A16Z{}, want: []string{"lambda-infra", "mu-bio", "nu-games", "xi-closed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.a.Client, tt.a.BaseURL = testClient(), srv.URL
			got, err := tt.a.Discover(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, c := range got {
				ids = append(ids, c.ID)
			}
			if !reflect.DeepEqual(ids, tt.want) {
				t.Errorf("got %v, want %v", ids, tt.want)
			}
		})
	}
}

func TestA16ZDiscoverErrors(t *testing.T) {
	tests := []struct{ name, body string }{
		{"no payload", `<html><body>maintenance</body></html>`},
		{"no companies", `<script>self.__next_f.push([1,"1:[\"$\",\"div\",null,{}]"])</script>`},
		{"bad array", `<script>self.__next_f.push([1,"{\"companies\":[{\"slug\":1}]}"])</script>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &A16Z{Client: testClient(), BaseURL: boardStatusServer(t, 200, tt.body).URL}
			if _, err := a.Discover(context.Background()); err == nil {
				t.Error("want error")
			}
		})
	}
	a := &A16Z{Client: testClient(), BaseURL: boardStatusServer(t, 404, "").URL}
	if _, err := a.Discover(context.Background()); err == nil {
		t.Error("404 should fail")
	}
}
