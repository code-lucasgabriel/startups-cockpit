package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// GitHubIssues collects jobs posted as issues in Brazilian job repositories
// such as backend-br/vagas and frontendbr/vagas. Each open issue is a job.
type GitHubIssues struct {
	Client   *Client
	BaseURL  string   // default https://api.github.com
	Repos    []string // "owner/repo"
	Token    string   // optional, raises the rate limit
	MaxPages int      // per repo, default 3
}

// NewGitHubIssues builds the collector. Slugs are "owner/repo". Params:
// token, max_pages.
func NewGitHubIssues(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("github: nil client")
	}
	g := &GitHubIssues{
		Client:   c,
		BaseURL:  boardBase(src, "https://api.github.com"),
		Token:    src.Params["token"],
		MaxPages: boardParamInt(src.Params, "max_pages", 3),
	}
	for _, s := range src.Slugs {
		s = strings.Trim(strings.TrimSpace(s), "/")
		owner, repo, ok := strings.Cut(s, "/")
		if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
			return nil, fmt.Errorf("github: slug %q is not owner/repo", s)
		}
		g.Repos = append(g.Repos, s)
	}
	if len(g.Repos) == 0 {
		return nil, errors.New("github: no repos in slugs")
	}
	return g, nil
}

// Name implements Collector.
func (g *GitHubIssues) Name() string { return "github" }

type ghIssue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	HTMLURL     string          `json:"html_url"`
	Body        string          `json:"body"`
	CreatedAt   string          `json:"created_at"`
	Labels      []ghLabel       `json:"labels"`
	PullRequest json.RawMessage `json:"pull_request"`
	User        struct {
		Login string `json:"login"`
	} `json:"user"`
}

type ghLabel struct {
	Name string `json:"name"`
}

// Fetch implements Collector. It follows the Link rel="next" header up to
// MaxPages per repo and skips pull requests.
func (g *GitHubIssues) Fetch(ctx context.Context) ([]model.RawJob, error) {
	header := []string{"Accept", "application/vnd.github+json", "X-GitHub-Api-Version", "2022-11-28"}
	if g.Token != "" {
		header = append(header, "Authorization", "Bearer "+g.Token)
	}
	var out []model.RawJob
	for _, repo := range g.Repos {
		next := strings.TrimRight(g.BaseURL, "/") + "/repos/" + repo + "/issues?state=open&per_page=100"
		for page := 0; next != "" && page < max(g.MaxPages, 1); page++ {
			body, link, err := g.get(ctx, next, header)
			if err != nil {
				return out, fmt.Errorf("github %s: %w", repo, err)
			}
			var issues []ghIssue
			if err := json.Unmarshal(body, &issues); err != nil {
				return out, fmt.Errorf("github %s: decode: %w", repo, err)
			}
			for _, is := range issues {
				if len(is.PullRequest) > 0 && string(is.PullRequest) != "null" {
					continue
				}
				out = append(out, mapGitHubIssue(repo, is))
			}
			next = ghNextLink(link)
		}
	}
	return out, nil
}

// get fetches a page and returns its Link header. Client.Get does not
// expose response headers, so the request goes through a copy of the
// client whose transport records the header; the shared client's per-host
// limiter still spaces the requests.
func (g *GitHubIssues) get(ctx context.Context, u string, header []string) ([]byte, string, error) {
	var link string
	var hc http.Client
	if g.Client.HTTP != nil {
		hc = *g.Client.HTTP
	}
	base := hc.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	hc.Transport = ghLinkTransport{base: base, link: &link}
	c := &Client{
		HTTP: &hc, UserAgent: g.Client.UserAgent, MaxRetries: g.Client.MaxRetries,
		Backoff: g.Client.Backoff, MinGap: 0,
	}
	// Space requests through the shared client's limiter first.
	if err := g.Client.wait(ctx, ghHost(u)); err != nil {
		return nil, "", err
	}
	body, err := c.Get(ctx, u, header...)
	return body, link, err
}

type ghLinkTransport struct {
	base http.RoundTripper
	link *string
}

func (t ghLinkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(r)
	if err == nil {
		*t.link = resp.Header.Get("Link")
	}
	return resp, err
}

func ghHost(u string) string {
	if _, rest, ok := strings.Cut(u, "://"); ok {
		u = rest
	}
	h, _, _ := strings.Cut(u, "/")
	return h
}

var reGHLink = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

// ghNextLink returns the rel="next" URL of a Link header, or "".
func ghNextLink(link string) string {
	for part := range strings.SplitSeq(link, ",") {
		if m := reGHLink.FindStringSubmatch(part); m != nil {
			return m[1]
		}
	}
	return ""
}

var (
	reGHBrackets = regexp.MustCompile(`^\s*[\[(]([^\])]*)[\])]\s*`)
	reGHCompany  = regexp.MustCompile(`(?i)^(.*\S)\s*(?:@|\s(?:na|no|at|pela|pelo)\s)\s*(.+)$`)
	reGHTrailing = regexp.MustCompile(`\s*[\[(][^\])]*[\])]\s*$`)
	reGHRemote   = regexp.MustCompile(`(?i)\b(remoto|remota|remote|home[\s-]?office|100% remoto)\b`)
	reGHContract = regexp.MustCompile(`(?i)^(pj|clt|cooperado|freela|freelancer|estágio|estagio|júnior|junior|pleno|sênior|senior|especialista|trainee|híbrido|hibrido|presencial|urgente)$`)
)

// ParseGitHubTitle extracts the bracketed prefixes (e.g. "[Remoto]",
// "[PJ]"), the role and the company from a job issue title such as
// "[Remoto] Dev Backend na Acme" or "Backend Developer @ Acme". Company is
// "" when no known pattern matches.
func ParseGitHubTitle(title string) (brackets []string, role, company string) {
	rest := strings.TrimSpace(title)
	for {
		m := reGHBrackets.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		brackets = append(brackets, strings.TrimSpace(rest[m[2]:m[3]]))
		rest = rest[m[1]:]
	}
	rest = strings.TrimSpace(strings.TrimLeft(rest, "-–:| "))
	role = rest
	if m := reGHCompany.FindStringSubmatch(rest); m != nil {
		company = strings.TrimSpace(reGHTrailing.ReplaceAllString(m[2], ""))
		company = strings.TrimRight(company, " .!-–")
		if company != "" {
			role = strings.TrimSpace(m[1])
		}
	}
	return brackets, role, company
}

func mapGitHubIssue(repo string, is ghIssue) model.RawJob {
	brackets, role, company := ParseGitHubTitle(is.Title)
	if role == "" {
		role = strings.TrimSpace(is.Title)
	}
	var names []string
	for _, l := range is.Labels {
		names = append(names, l.Name)
	}
	remote := false
	for _, n := range names {
		if reGHRemote.MatchString(n) {
			remote = true
		}
	}
	location := ""
	for _, b := range brackets {
		switch {
		case reGHRemote.MatchString(b):
			remote = true
		case location == "" && b != "" && !reGHContract.MatchString(b):
			location = b
		}
	}
	if remote {
		location = "Remoto"
	}
	tags := boardLowerAll(names)
	tags = append(tags, "hq:BR")
	r := model.RawJob{
		Source:      "github",
		ExternalID:  repo + "#" + strconv.Itoa(is.Number),
		Company:     company,
		CompanySlug: boardSlug(company),
		Title:       role,
		URL:         is.HTMLURL,
		Location:    location,
		Remote:      remote,
		Description: strings.TrimSpace(is.Body),
		Tags:        tags,
		PostedAt:    boardParseTime(is.CreatedAt),
		Extra:       map[string]string{"repo": repo, "title": strings.TrimSpace(is.Title)},
	}
	if is.User.Login != "" {
		r.Extra["author"] = is.User.Login
	}
	return r
}
