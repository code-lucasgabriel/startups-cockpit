package collectors

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// detectFakes starts one fake per ATS and returns the bases pointing at them.
func detectFakes(t *testing.T, gh, lever, ashby map[string]string) (ATSBases, [3]*atsFake) {
	t.Helper()
	g, l, a := newATSFake(t, gh), newATSFake(t, lever), newATSFake(t, ashby)
	return ATSBases{Greenhouse: g.URL, Lever: l.URL + "/", Ashby: a.URL}, [3]*atsFake{g, l, a}
}

func TestDetectATSOrderPerSlug(t *testing.T) {
	bases, f := detectFakes(t,
		map[string]string{"/v1/boards/acmelabs/jobs": `{"jobs":[],"meta":{"total":0}}`},
		map[string]string{"/v0/postings/acme": `[]`},
		map[string]string{"/posting-api/job-board/acme": `{"apiVersion":"1","jobs":[]}`},
	)
	ats, slug, err := DetectATS(context.Background(), testClient(), []string{"acme", "acmelabs"}, bases)
	if err != nil || ats != "lever" || slug != "acme" {
		t.Fatalf("got %q %q %v, want lever acme (lever beats ashby, first slug beats second)", ats, slug, err)
	}
	if got := f[0].Hits(); !slices.Equal(got, []string{"/v1/boards/acme/jobs"}) {
		t.Errorf("greenhouse hits = %v", got)
	}
	if got := f[1].Hits(); !slices.Equal(got, []string{"/v0/postings/acme?mode=json&limit=1"}) {
		t.Errorf("lever hits = %v", got)
	}
	if got := f[2].Hits(); len(got) != 0 {
		t.Errorf("ashby probed after a match: %v", got)
	}
}

func TestDetectATSGreenhouseFirst(t *testing.T) {
	bases, _ := detectFakes(t,
		map[string]string{"/v1/boards/acme/jobs": "testdata/greenhouse/acme_jobs.json"},
		map[string]string{"/v0/postings/acme": `[]`},
		nil,
	)
	ats, slug, err := DetectATS(context.Background(), testClient(), []string{"acme"}, bases)
	if err != nil || ats != "greenhouse" || slug != "acme" {
		t.Fatalf("got %q %q %v", ats, slug, err)
	}
}

func TestDetectATSSkipsBadShapesAndFindsAshby(t *testing.T) {
	bases, f := detectFakes(t,
		map[string]string{"/v1/boards/a/jobs": `{"error":"not a board"}`},
		map[string]string{"/v0/postings/a": `{"ok":false}`},
		map[string]string{"/posting-api/job-board/b": "testdata/ashby/hooli.json", "/posting-api/job-board/a": `<html>`},
	)
	ats, slug, err := DetectATS(context.Background(), testClient(), []string{"a", " ", "b"}, bases)
	if err != nil || ats != "ashby" || slug != "b" {
		t.Fatalf("got %q %q %v", ats, slug, err)
	}
	if got := f[2].Hits(); !slices.Equal(got, []string{"/posting-api/job-board/a", "/posting-api/job-board/b"}) {
		t.Errorf("ashby hits = %v", got)
	}
}

func TestDetectATSNotFound(t *testing.T) {
	bases, _ := detectFakes(t, nil, nil, nil)
	_, _, err := DetectATS(context.Background(), testClient(), []string{"nobody"}, bases)
	if !errors.Is(err, ErrNoATS) || err.Error() != ErrNoATS.Error() {
		t.Errorf("err = %v, want bare ErrNoATS", err)
	}

	bases, _ = detectFakes(t, map[string]string{"/v1/boards/nobody/jobs": "status:503"}, nil, nil)
	_, _, err = DetectATS(context.Background(), testClient(), []string{"nobody"}, bases)
	if !errors.Is(err, ErrNoATS) || !strings.Contains(err.Error(), "greenhouse nobody") || !strings.Contains(err.Error(), "503") {
		t.Errorf("err = %v, want ErrNoATS plus the 503", err)
	}
}

func TestDetectATSContextAndNilClient(t *testing.T) {
	bases, _ := detectFakes(t, nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := DetectATS(ctx, testClient(), []string{"a"}, bases); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if _, _, err := DetectATS(context.Background(), nil, []string{"a"}, bases); err == nil {
		t.Error("nil client should fail")
	}
}

func TestATSBasesDefaults(t *testing.T) {
	b := ATSBases{}.orDefault()
	if b.Greenhouse != GreenhouseBaseURL || b.Lever != LeverBaseURL || b.Ashby != AshbyBaseURL {
		t.Errorf("defaults = %+v", b)
	}
}

func TestDetectCompany(t *testing.T) {
	bases, _ := detectFakes(t,
		nil,
		map[string]string{"/v0/postings/acme-labs": `[]`},
		map[string]string{"/posting-api/job-board/legacy": `{"jobs":[]}`},
	)
	c := &model.Company{Name: "Acme Labs", Domain: "acme.io"}
	if err := DetectCompany(context.Background(), testClient(), c, bases); err != nil {
		t.Fatal(err)
	}
	if c.ATS != "lever" || c.ATSSlug != "acme-labs" {
		t.Errorf("company = %+v", c)
	}

	// A slug already on the company is tried first.
	c = &model.Company{Name: "Acme Labs", ATSSlug: "Legacy"}
	if err := DetectCompany(context.Background(), testClient(), c, bases); err != nil || c.ATS != "ashby" || c.ATSSlug != "legacy" {
		t.Errorf("company = %+v err=%v", c, err)
	}

	c = &model.Company{Name: "Nobody Corp", ATS: "old"}
	err := DetectCompany(context.Background(), testClient(), c, bases)
	if !errors.Is(err, ErrNoATS) || c.ATS != "old" || c.ATSSlug != "" {
		t.Errorf("not found: company=%+v err=%v", c, err)
	}
	if err := DetectCompany(context.Background(), testClient(), &model.Company{}, bases); err == nil {
		t.Error("no candidates should fail")
	}
	if err := DetectCompany(context.Background(), testClient(), nil, bases); err == nil {
		t.Error("nil company should fail")
	}
}

func TestSlugCandidates(t *testing.T) {
	for _, tc := range []struct {
		name, domain string
		want         []string
	}{
		{"Acme Labs", "acme.io", []string{"acme", "acmelabs", "acme-labs"}},
		{"ACME LABS", "", []string{"acmelabs", "acme-labs"}},
		{"Acme", "acme.io", []string{"acme"}},
		{"Café São Paulo Ltda.", "https://www.cafe-sp.com.br/jobs?x=1", []string{"cafe-sp", "cafesp", "cafesaopaulo", "cafe-sao-paulo"}},
		{"Acme, Inc.", "jobs.acme.co.uk", []string{"acme"}},
		{"Globex S.A.", "globex.com", []string{"globex"}},
		{"Ünïcode 株式会社 Co", "localhost:8080", []string{"localhost", "unicodeco", "unicode-co"}},
		{"Inc", "", []string{"inc"}},
		{"", "...", nil},
		{"  ", "", nil},
	} {
		got := SlugCandidates(tc.name, tc.domain)
		if !slices.Equal(got, tc.want) && !(len(got) == 0 && len(tc.want) == 0) {
			t.Errorf("SlugCandidates(%q, %q) = %v, want %v", tc.name, tc.domain, got, tc.want)
		}
	}
}
