package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// A16Z discovers hiring companies from the a16z portfolio job board. Like
// YC it returns companies, not jobs: their ATS is detected later and the
// greenhouse, lever and ashby collectors fetch the jobs.
//
// The board has no public API. Its companies page is server rendered and
// carries every company (name, domain, markets, stage, job count) in the
// page's embedded rendering payload, which this parser reads.
type A16Z struct {
	Client  *Client
	BaseURL string // default https://jobs.a16z.com

	// Markets keeps companies in any of these a16z markets (lowercase,
	// e.g. "enterprise", "infra", "fintech"). Empty means every market.
	Markets []string
	// MinJobs drops companies with fewer open jobs. Default 1.
	MinJobs int
}

// NewA16Z builds the a16z discoverer. Params: market (comma separated,
// case insensitive) and min_jobs.
func NewA16Z(src profile.Source, c *Client) (Discoverer, error) {
	if c == nil {
		return nil, errors.New("a16z: nil client")
	}
	minJobs := 1
	if v, err := strconv.Atoi(strings.TrimSpace(src.Params["min_jobs"])); err == nil && v >= 0 {
		minJobs = v
	}
	return &A16Z{
		Client:  c,
		BaseURL: boardBase(src, "https://jobs.a16z.com"),
		Markets: ycList(src.Params["market"]),
		MinJobs: minJobs,
	}, nil
}

// Name implements Discoverer.
func (a *A16Z) Name() string { return "a16z" }

type a16zCompany struct {
	Slug     string   `json:"slug"`
	Name     string   `json:"name"`
	Domain   string   `json:"domain"`
	Location string   `json:"location"`
	Markets  []string `json:"markets"`
	Stage    string   `json:"stage"`
	JobCount int      `json:"jobCount"`
}

// Discover implements Discoverer.
func (a *A16Z) Discover(ctx context.Context) ([]model.Company, error) {
	body, err := a.Client.Get(ctx, strings.TrimRight(a.BaseURL, "/")+"/companies")
	if err != nil {
		return nil, fmt.Errorf("a16z: %w", err)
	}
	all, err := parseA16ZCompanies(body)
	if err != nil {
		return nil, fmt.Errorf("a16z: %w", err)
	}
	var out []model.Company
	for _, c := range all {
		if c.Slug == "" || c.JobCount < a.MinJobs || !a.keep(c) {
			continue
		}
		out = append(out, mapA16Z(c))
	}
	return out, nil
}

func (a *A16Z) keep(c a16zCompany) bool {
	if len(a.Markets) == 0 {
		return true
	}
	have := boardLowerAll(c.Markets)
	return ycAny(a.Markets, func(m string) bool {
		return ycAny(have, func(h string) bool { return h == m })
	})
}

// reNextPush matches the string chunks a Next.js page streams its
// rendering payload in: self.__next_f.push([1,"..."]).
var reNextPush = regexp.MustCompile(`self\.__next_f\.push\(\[1,("(?:[^"\\]|\\.)*")\]\)`)

// parseA16ZCompanies joins the page's payload chunks and decodes the first
// "companies" array in it.
func parseA16ZCompanies(page []byte) ([]a16zCompany, error) {
	var payload strings.Builder
	for _, m := range reNextPush.FindAllSubmatch(page, -1) {
		var chunk string
		if err := json.Unmarshal(m[1], &chunk); err != nil {
			return nil, fmt.Errorf("decode page payload: %w", err)
		}
		payload.WriteString(chunk)
	}
	const key = `"companies":`
	s := payload.String()
	i := strings.Index(s, key+"[")
	if i < 0 {
		return nil, errors.New("companies list not found in page (layout changed?)")
	}
	var all []a16zCompany
	if err := json.NewDecoder(strings.NewReader(s[i+len(key):])).Decode(&all); err != nil {
		return nil, fmt.Errorf("decode companies: %w", err)
	}
	return all, nil
}

func mapA16Z(c a16zCompany) model.Company {
	tags := append([]string{"a16z", c.Stage}, c.Markets...)
	tags = boardLowerAll(tags)
	loc := strings.ToLower(c.Location)
	if strings.Contains(loc, "brazil") || strings.Contains(loc, "brasil") {
		tags = append(tags, "hq:BR")
	}
	return model.Company{
		ID:     c.Slug,
		Name:   strings.TrimSpace(c.Name),
		Domain: ycDomain(c.Domain),
		Tags:   tags,
		Source: "a16z",
	}
}
