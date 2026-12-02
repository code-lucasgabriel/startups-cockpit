package collectors

import (
	"fmt"
	"slices"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Registers the board, feed and Brazil collectors.
func init() {
	Register("himalayas", NewHimalayas)
	Register("remotive", NewRemotive)
	Register("remoteok", NewRemoteOK)
	Register("wwr", NewWWR)
	Register("hn", NewHN)
	Register("github", NewGitHubIssues)
	Register("gupy", NewGupy)
	Register("jobicy", NewJobicy)
}

// discoverers maps a source name to a Discoverer constructor. Discoverers find
// companies instead of jobs (e.g. the YC directory).
var discoverers = map[string]func(profile.Source, *Client) (Discoverer, error){
	"yc":   NewYC,
	"a16z": NewA16Z,
}

// IsDiscoverer reports whether name is a company-discovery source.
func IsDiscoverer(name string) bool {
	_, ok := discoverers[name]
	return ok
}

// BuildDiscoverer returns the discoverer configured by src.
func BuildDiscoverer(src profile.Source, c *Client) (Discoverer, error) {
	if c == nil {
		return nil, fmt.Errorf("collectors: build %q: nil client", src.Name)
	}
	f, ok := discoverers[src.Name]
	if !ok {
		return nil, fmt.Errorf("collectors: unknown discoverer %q", src.Name)
	}
	return f(src, c)
}

// DiscovererNames returns the registered discoverer names, sorted.
func DiscovererNames() []string {
	names := make([]string, 0, len(discoverers))
	for n := range discoverers {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}
