package collectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// GreenhouseBaseURL is the public Greenhouse Job Board API.
const GreenhouseBaseURL = "https://boards-api.greenhouse.io"

// Greenhouse collects jobs from Greenhouse job boards, one board token per
// slug. Fetch returns the jobs of every board that answered, plus a joined
// *SlugError for each board that failed (e.g. 404 for a dead token).
type Greenhouse struct {
	Client  *Client
	BaseURL string // defaults to GreenhouseBaseURL
	Slugs   []string
}

func newGreenhouse(src profile.Source, c *Client) (Collector, error) {
	return &Greenhouse{Client: c, BaseURL: atsBaseURL(src, GreenhouseBaseURL), Slugs: src.Slugs}, nil
}

// Name implements Collector.
func (g *Greenhouse) Name() string { return "greenhouse" }

// Fetch implements Collector.
func (g *Greenhouse) Fetch(ctx context.Context) ([]model.RawJob, error) {
	return atsFetchAll(ctx, g.Name(), g.Client, g.Slugs, g.fetchBoard)
}

func (g *Greenhouse) base() string {
	if g.BaseURL == "" {
		return GreenhouseBaseURL
	}
	return strings.TrimRight(g.BaseURL, "/")
}

type ghNamed struct {
	Name string `json:"name"`
}

type ghJob struct {
	ID             int64     `json:"id"`
	Title          string    `json:"title"`
	UpdatedAt      string    `json:"updated_at"`
	FirstPublished string    `json:"first_published"`
	AbsoluteURL    string    `json:"absolute_url"`
	CompanyName    string    `json:"company_name"`
	Location       ghNamed   `json:"location"`
	Content        string    `json:"content"`
	Departments    []ghNamed `json:"departments"`
	Offices        []ghNamed `json:"offices"`
}

type ghJobsResponse struct {
	Jobs []ghJob `json:"jobs"`
}

func (g *Greenhouse) fetchBoard(ctx context.Context, token string) ([]model.RawJob, error) {
	u := fmt.Sprintf("%s/v1/boards/%s/jobs?content=true", g.base(), url.PathEscape(token))
	body, err := g.Client.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp ghJobsResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode jobs: %w", err)
	}
	company := g.companyName(ctx, token, resp.Jobs)
	jobs := make([]model.RawJob, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		jobs = append(jobs, ghToRaw(j, company, token))
	}
	return jobs, nil
}

// companyName prefers the company_name the jobs carry; when absent it asks
// the board endpoint, and falls back to the token if that fails too.
func (g *Greenhouse) companyName(ctx context.Context, token string, jobs []ghJob) string {
	for _, j := range jobs {
		if n := strings.TrimSpace(j.CompanyName); n != "" {
			return n
		}
	}
	if len(jobs) == 0 {
		return token
	}
	body, err := g.Client.Get(ctx, fmt.Sprintf("%s/v1/boards/%s", g.base(), url.PathEscape(token)))
	if err != nil {
		return token
	}
	var b ghNamed
	if json.Unmarshal(body, &b) != nil || strings.TrimSpace(b.Name) == "" {
		return token
	}
	return strings.TrimSpace(b.Name)
}

func ghToRaw(j ghJob, company, token string) model.RawJob {
	r := model.RawJob{
		Source:      "greenhouse",
		ExternalID:  strconv.FormatInt(j.ID, 10),
		Company:     company,
		CompanySlug: token,
		Title:       strings.TrimSpace(j.Title),
		URL:         j.AbsoluteURL,
		Location:    strings.TrimSpace(j.Location.Name),
		Remote:      atsContainsRemote(j.Location.Name),
		Description: StripHTML(j.Content),
		PostedAt:    atsParseTime(j.FirstPublished, j.UpdatedAt),
	}
	r.Extra = atsPutExtra(r.Extra, "departments", ghNames(j.Departments))
	r.Extra = atsPutExtra(r.Extra, "offices", ghNames(j.Offices))
	r.Extra = atsPutExtra(r.Extra, "updated_at", j.UpdatedAt)
	return r
}

func ghNames(ns []ghNamed) string {
	var out []string
	for _, n := range ns {
		if s := strings.TrimSpace(n.Name); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, ", ")
}

// atsParseTime returns the first value that parses as RFC 3339.
func atsParseTime(vals ...string) time.Time {
	for _, v := range vals {
		if t, err := time.Parse(time.RFC3339, strings.TrimSpace(v)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
