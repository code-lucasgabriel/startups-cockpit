//go:build registry

package collectors

// Registers the board, feed and Brazil collectors. The YC directory is a
// Discoverer, not a Collector, so it is wired separately (see NewYC).
func init() {
	Register("himalayas", NewHimalayas)
	Register("remotive", NewRemotive)
	Register("remoteok", NewRemoteOK)
	Register("wwr", NewWWR)
	Register("hn", NewHN)
	Register("github", NewGitHubIssues)
	Register("gupy", NewGupy)
}
