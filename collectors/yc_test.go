package collectors

import (
	"context"
	"reflect"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewYC(t *testing.T) {
	if _, err := NewYC(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	d, err := NewYC(profile.Source{Params: map[string]string{"stage": "Early, growth", "industry": "Fintech", "region": " Latin America ,"}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	y := d.(*YC)
	if y.Name() != "yc" || !reflect.DeepEqual(y.Stages, []string{"early", "growth"}) ||
		!reflect.DeepEqual(y.Industries, []string{"fintech"}) || !reflect.DeepEqual(y.Regions, []string{"latin america"}) {
		t.Errorf("got %+v", y)
	}
}

func TestYCDiscover(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/api/companies/all.json": "yc/all.json"})
	y := &YC{Client: testClient(), BaseURL: srv.URL}
	got, err := y.Discover(context.Background())
	if err != nil {
		t.Fatalf("err=%v requests=%v", err, seen())
	}
	want := []model.Company{
		{
			ID: "rho-payments", Name: "Rho Payments", Domain: "rhopay.example.com", Source: "yc",
			Tags: []string{"yc", "w24", "early", "fintech", "payments", "b2b", "hq:BR"},
		},
		{
			ID: "sigma-dev-tools", Name: "Sigma Dev Tools", Domain: "sigma.example.dev", Source: "yc",
			Tags: []string{"yc", "s21", "growth", "b2b", "developer tools", "open source"},
		},
		{ID: "upsilon", Name: "Upsilon", Source: "yc", Tags: []string{"yc", "x25"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestYCDiscoverFiltered(t *testing.T) {
	srv, _ := boardServer(t, map[string]string{"/api/companies/all.json": "yc/all.json"})
	tests := []struct {
		name string
		y    YC
		want []string
	}{
		{name: "stage", y: YC{Stages: []string{"growth"}}, want: []string{"sigma-dev-tools"}},
		{name: "industry via tags", y: YC{Industries: []string{"developer tools", "payments"}}, want: []string{"rho-payments", "sigma-dev-tools"}},
		{name: "industry no match", y: YC{Industries: []string{"web3"}}},
		{name: "region", y: YC{Regions: []string{"brazil"}}, want: []string{"rho-payments"}},
		{name: "region from locations", y: YC{Regions: []string{"san francisco"}}, want: []string{"sigma-dev-tools"}},
		{name: "combined", y: YC{Stages: []string{"early"}, Regions: []string{"usa"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.y.Client, tt.y.BaseURL = testClient(), srv.URL
			cs, err := tt.y.Discover(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, c := range cs {
				ids = append(ids, c.ID)
			}
			if !reflect.DeepEqual(ids, tt.want) {
				t.Errorf("ids = %v, want %v", ids, tt.want)
			}
		})
	}
}

func TestYCErrors(t *testing.T) {
	y := &YC{Client: testClient(), BaseURL: boardStatusServer(t, 500, "").URL}
	y.Client.MaxRetries = 0
	if _, err := y.Discover(context.Background()); err == nil {
		t.Error("500 should fail")
	}
	y.BaseURL = boardStatusServer(t, 200, `{"a":1}`).URL
	if _, err := y.Discover(context.Background()); err == nil {
		t.Error("object should fail")
	}
}

func TestYCBatchAndDomain(t *testing.T) {
	batches := map[string]string{
		"Winter 2024": "w24", "summer 2019": "s19", "Fall 2024": "f24", "Autumn 2024": "f24",
		"Spring 2025": "x25", "W21": "w21", " S05 ": "s05", "IK12": "ik12", "": "", "Winter 24": "w24",
	}
	for in, want := range batches {
		if got := ycBatch(in); got != want {
			t.Errorf("ycBatch(%q) = %q, want %q", in, got, want)
		}
	}
	domains := map[string]string{
		"https://www.Acme.com/": "acme.com", "acme.io": "acme.io", "http://app.acme.dev:8080/x": "app.acme.dev",
		"": "", "http://[::1": "",
	}
	for in, want := range domains {
		if got := ycDomain(in); got != want {
			t.Errorf("ycDomain(%q) = %q, want %q", in, got, want)
		}
	}
}
