package collectors

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Constructor builds a Collector from its config entry and the shared client.
type Constructor func(src profile.Source, c *Client) (Collector, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Constructor{}
)

func init() {
	Register("greenhouse", newGreenhouse)
	Register("lever", newLever)
	Register("ashby", newAshby)
}

// Register makes a collector available to Build under name. Sources call it
// from an init function in their own file. It panics if name is empty, f is
// nil or name is already registered, since that is a programming error.
func Register(name string, f func(profile.Source, *Client) (Collector, error)) {
	if name == "" || f == nil {
		panic("collectors: Register with empty name or nil constructor")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, dup := registry[name]; dup {
		panic("collectors: Register called twice for " + name)
	}
	registry[name] = f
}

// Names returns the registered collector names, sorted.
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for n := range registry {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Build returns the collector configured by src. Unknown names and a nil
// client are errors. Every collector honors src.Params["base_url"] as an
// override of its API base URL.
func Build(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, fmt.Errorf("collectors: build %q: nil client", src.Name)
	}
	registryMu.RLock()
	f, ok := registry[src.Name]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("collectors: unknown source %q (known: %s)", src.Name, strings.Join(Names(), ", "))
	}
	return f(src, c)
}

// SlugError is one failed board inside an ATS collector's Fetch. ATS
// collectors return it (joined with errors.Join) next to the jobs of the
// boards that worked, so one dead slug does not hide the others.
type SlugError struct {
	Source string
	Slug   string
	Err    error
}

func (e *SlugError) Error() string { return fmt.Sprintf("%s %s: %v", e.Source, e.Slug, e.Err) }
func (e *SlugError) Unwrap() error { return e.Err }

// atsFetchAll runs fetch for every slug and gathers the jobs. A failing slug
// (404, bad JSON, server error after retries) becomes a *SlugError and the
// loop goes on; the result is the partial job list plus errors.Join of the
// failures. A cancelled context stops the loop and is returned as is.
func atsFetchAll(ctx context.Context, source string, c *Client, slugs []string,
	fetch func(ctx context.Context, slug string) ([]model.RawJob, error)) ([]model.RawJob, error) {
	if c == nil {
		return nil, fmt.Errorf("%s: nil client", source)
	}
	var jobs []model.RawJob
	var errs []error
	for _, slug := range slugs {
		if err := ctx.Err(); err != nil {
			return jobs, errors.Join(append(errs, err)...)
		}
		got, err := fetch(ctx, slug)
		if err != nil {
			if ctx.Err() != nil {
				return jobs, errors.Join(append(errs, ctx.Err())...)
			}
			errs = append(errs, &SlugError{Source: source, Slug: slug, Err: err})
			continue
		}
		jobs = append(jobs, got...)
	}
	return jobs, errors.Join(errs...)
}

// atsBaseURL returns the base_url param when set, else def, without a
// trailing slash.
func atsBaseURL(src profile.Source, def string) string {
	if b := strings.TrimSpace(src.Params["base_url"]); b != "" {
		return strings.TrimRight(b, "/")
	}
	return def
}

// atsJoinLocations joins a primary location and extra ones with "; ",
// skipping blanks and repeats.
func atsJoinLocations(primary string, more ...string) string {
	seen := map[string]bool{}
	var out []string
	for _, l := range append([]string{primary}, more...) {
		l = strings.TrimSpace(l)
		if l == "" || seen[strings.ToLower(l)] {
			continue
		}
		seen[strings.ToLower(l)] = true
		out = append(out, l)
	}
	return strings.Join(out, "; ")
}

// atsPutExtra sets m[k]=v when v is not blank, creating m if needed.
func atsPutExtra(m map[string]string, k, v string) map[string]string {
	v = strings.TrimSpace(v)
	if v == "" {
		return m
	}
	if m == nil {
		m = map[string]string{}
	}
	m[k] = v
	return m
}

func atsContainsRemote(s string) bool { return strings.Contains(strings.ToLower(s), "remote") }
