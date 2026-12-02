package collectors

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// atsFake serves routes keyed by URL path. A value starting with
// "testdata/" is served from that file, "status:N" answers with code N and
// anything else is sent as the body. Unknown paths get 404. Every request
// URI is recorded in order.
type atsFake struct {
	*httptest.Server
	mu   sync.Mutex
	hits []string
}

func newATSFake(t *testing.T, routes map[string]string) *atsFake {
	t.Helper()
	f := &atsFake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits = append(f.hits, r.URL.RequestURI())
		f.mu.Unlock()
		v, ok := routes[r.URL.Path]
		switch {
		case !ok:
			http.Error(w, `{"ok":false,"error":"Document not found"}`, http.StatusNotFound)
		case strings.HasPrefix(v, "status:"):
			code, _ := strconv.Atoi(strings.TrimPrefix(v, "status:"))
			w.WriteHeader(code)
		case strings.HasPrefix(v, "testdata/"):
			b, err := os.ReadFile(v)
			if err != nil {
				t.Errorf("fixture: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(b)
		default:
			w.Write([]byte(v))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *atsFake) Hits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.hits)
}

func TestBuildRegisteredATS(t *testing.T) {
	c := testClient()
	for _, tc := range []struct {
		src      profile.Source
		wantName string
		wantBase string
	}{
		{profile.Source{Name: "greenhouse", Slugs: []string{"acme"}}, "greenhouse", GreenhouseBaseURL},
		{profile.Source{Name: "greenhouse", Params: map[string]string{"base_url": "http://x/ "}}, "greenhouse", "http://x"},
		{profile.Source{Name: "lever"}, "lever", LeverBaseURL},
		{profile.Source{Name: "lever", Params: map[string]string{"region": "EU"}}, "lever", LeverEUBaseURL},
		{profile.Source{Name: "lever", Params: map[string]string{"region": "eu", "base_url": "http://y"}}, "lever", "http://y"},
		{profile.Source{Name: "ashby", Slugs: []string{"hooli"}}, "ashby", AshbyBaseURL},
	} {
		col, err := Build(tc.src, c)
		if err != nil {
			t.Fatalf("Build(%+v): %v", tc.src, err)
		}
		if col.Name() != tc.wantName {
			t.Errorf("name = %q, want %q", col.Name(), tc.wantName)
		}
		var base string
		var slugs []string
		switch v := col.(type) {
		case *Greenhouse:
			base, slugs = v.BaseURL, v.Slugs
		case *Lever:
			base, slugs = v.BaseURL, v.Slugs
		case *Ashby:
			base, slugs = v.BaseURL, v.Slugs
		}
		if base != tc.wantBase {
			t.Errorf("%s base = %q, want %q", tc.wantName, base, tc.wantBase)
		}
		if !slices.Equal(slugs, tc.src.Slugs) {
			t.Errorf("%s slugs = %v, want %v", tc.wantName, slugs, tc.src.Slugs)
		}
	}
}

func TestBuildErrors(t *testing.T) {
	if _, err := Build(profile.Source{Name: "nope"}, testClient()); err == nil || !strings.Contains(err.Error(), "unknown source") {
		t.Errorf("unknown source err = %v", err)
	}
	if _, err := Build(profile.Source{Name: "greenhouse"}, nil); err == nil {
		t.Error("nil client should fail")
	}
	if _, err := Build(profile.Source{Name: "lever", Params: map[string]string{"region": "apac"}}, testClient()); err == nil {
		t.Error("unknown lever region should fail")
	}
}

type stubCollector struct{}

func (stubCollector) Name() string                                  { return "stub-ats-test" }
func (stubCollector) Fetch(context.Context) ([]model.RawJob, error) { return nil, nil }

func TestRegister(t *testing.T) {
	Register("stub-ats-test", func(profile.Source, *Client) (Collector, error) { return stubCollector{}, nil })
	t.Cleanup(func() {
		registryMu.Lock()
		delete(registry, "stub-ats-test")
		registryMu.Unlock()
	})
	if !slices.Contains(Names(), "stub-ats-test") || !slices.Contains(Names(), "greenhouse") {
		t.Errorf("Names() = %v", Names())
	}
	col, err := Build(profile.Source{Name: "stub-ats-test"}, testClient())
	if err != nil || col.Name() != "stub-ats-test" {
		t.Fatalf("Build stub: %v %v", col, err)
	}
	for name, f := range map[string]func(profile.Source, *Client) (Collector, error){
		"stub-ats-test": func(profile.Source, *Client) (Collector, error) { return nil, nil },
		"":              func(profile.Source, *Client) (Collector, error) { return nil, nil },
		"x-nil":         nil,
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Register(%q) should panic", name)
				}
			}()
			Register(name, f)
		}()
	}
}

func TestATSFetchAllPartialAndCancel(t *testing.T) {
	boom := errors.New("boom")
	fetch := func(_ context.Context, slug string) ([]model.RawJob, error) {
		if slug == "bad" {
			return nil, boom
		}
		return []model.RawJob{{ExternalID: slug}}, nil
	}
	jobs, err := atsFetchAll(context.Background(), "x", testClient(), []string{"a", "bad", "b"}, fetch)
	if len(jobs) != 2 {
		t.Errorf("jobs = %v", jobs)
	}
	var se *SlugError
	if !errors.As(err, &se) || se.Slug != "bad" || se.Source != "x" || !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "x bad: boom") {
		t.Errorf("message = %q", err.Error())
	}

	if _, err := atsFetchAll(context.Background(), "x", nil, []string{"a"}, fetch); err == nil {
		t.Error("nil client should fail")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	jobs, err = atsFetchAll(ctx, "x", testClient(), []string{"a"}, fetch)
	if len(jobs) != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: jobs=%v err=%v", jobs, err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancelling := func(_ context.Context, slug string) ([]model.RawJob, error) {
		cancel()
		return nil, context.Canceled
	}
	_, err = atsFetchAll(ctx, "x", testClient(), []string{"a", "b"}, cancelling)
	var se2 *SlugError
	if !errors.Is(err, context.Canceled) || errors.As(err, &se2) {
		t.Errorf("cancel mid-loop err = %v", err)
	}
}

func TestATSJoinLocations(t *testing.T) {
	got := atsJoinLocations(" Remote - BR ", "", "remote - br", "Remote - AR")
	if got != "Remote - BR; Remote - AR" {
		t.Errorf("got %q", got)
	}
}
