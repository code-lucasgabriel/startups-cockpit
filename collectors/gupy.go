package collectors

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Gupy collects jobs from the Gupy portal, the main ATS of Brazilian
// companies, through the JSON API its public search page loads
// (portal.gupy.io/api/job-search/jobs; robots.txt allows the portal). The
// older portal.api.gupy.io/api/job endpoint was retired in 2026.
type Gupy struct {
	Client     *Client
	BaseURL    string   // default https://portal.gupy.io
	Queries    []string // search terms, e.g. "desenvolvedor", "backend"
	RemoteOnly bool     // keep only workplaceType == "remote" (default true)
	PageSize   int      // default 100
	MaxPages   int      // per query, default 5
}

// NewGupy builds the Gupy collector. Slugs are the search queries. Params:
// remote_only ("false" keeps hybrid and on-site jobs), max_pages.
func NewGupy(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("gupy: nil client")
	}
	g := &Gupy{
		Client:     c,
		BaseURL:    boardBase(src, "https://portal.gupy.io"),
		RemoteOnly: !strings.EqualFold(strings.TrimSpace(src.Params["remote_only"]), "false"),
		PageSize:   100,
		MaxPages:   boardParamInt(src.Params, "max_pages", 5),
	}
	for _, q := range src.Slugs {
		if q = strings.TrimSpace(q); q != "" {
			g.Queries = append(g.Queries, q)
		}
	}
	if len(g.Queries) == 0 {
		return nil, errors.New("gupy: no search queries in slugs")
	}
	return g, nil
}

// Name implements Collector.
func (g *Gupy) Name() string { return "gupy" }

type gupyResponse struct {
	Data       []gupyJob `json:"data"`
	Pagination struct {
		Offset int `json:"offset"`
		Limit  int `json:"limit"`
		Total  int `json:"total"`
	} `json:"pagination"`
}

type gupyJob struct {
	ID             boardID `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	CareerPageName string  `json:"careerPageName"`
	CareerPageURL  string  `json:"careerPageUrl"`
	JobURL         string  `json:"jobUrl"`
	City           string  `json:"city"`
	State          string  `json:"state"`
	Country        string  `json:"country"`
	WorkplaceType  string  `json:"workplaceType"`
	Type           string  `json:"type"`
	PublishedDate  string  `json:"publishedDate"`
}

// Fetch implements Collector. Each query is paged by offset until
// pagination.total or MaxPages; jobs found by several queries are kept once.
func (g *Gupy) Fetch(ctx context.Context) ([]model.RawJob, error) {
	size := g.PageSize
	if size <= 0 {
		size = 100
	}
	var out []model.RawJob
	seen := map[boardID]bool{}
	for _, query := range g.Queries {
		offset := 0
		for page := 0; page < max(g.MaxPages, 1); page++ {
			q := url.Values{}
			q.Set("jobName", query)
			q.Set("offset", strconv.Itoa(offset))
			q.Set("limit", strconv.Itoa(size))
			body, err := g.Client.Get(ctx, strings.TrimRight(g.BaseURL, "/")+"/api/job-search/jobs?"+q.Encode(), "Accept", "application/json")
			if err != nil {
				return out, fmt.Errorf("gupy %q: %w", query, err)
			}
			var resp gupyResponse
			if err := json.Unmarshal(body, &resp); err != nil {
				return out, fmt.Errorf("gupy %q: decode: %w", query, err)
			}
			for _, j := range resp.Data {
				if seen[j.ID] {
					continue
				}
				seen[j.ID] = true
				if g.RemoteOnly && !strings.EqualFold(j.WorkplaceType, "remote") {
					continue
				}
				out = append(out, mapGupy(j))
			}
			offset += len(resp.Data)
			// A short page also ends the query, in case the total is off.
			if len(resp.Data) < size || offset >= resp.Pagination.Total {
				break
			}
		}
	}
	return out, nil
}

// gupyContract maps Gupy vacancy types to the contract hints of the model.
var gupyContract = map[string]string{
	"vacancy_type_effective":    model.ContractCLT,
	"vacancy_type_legal_entity": model.ContractPJ,
	"vacancy_legal_entity":      model.ContractPJ, // spelling used by the job-search endpoint
	"vacancy_type_autonomous":   model.ContractPJ,
	"vacancy_type_freelancer":   model.ContractPJ,
}

func mapGupy(j gupyJob) model.RawJob {
	var loc []string
	for _, p := range []string{j.City, j.State, j.Country} {
		if p = strings.TrimSpace(p); p != "" {
			loc = append(loc, p)
		}
	}
	remote := strings.EqualFold(j.WorkplaceType, "remote")
	location := strings.Join(loc, ", ")
	if remote && location == "" {
		location = "Remoto"
	}
	r := model.RawJob{
		Source:      "gupy",
		ExternalID:  string(j.ID),
		Company:     strings.TrimSpace(j.CareerPageName),
		CompanySlug: gupySlug(cmp.Or(j.CareerPageURL, j.JobURL), j.CareerPageName),
		Title:       strings.TrimSpace(j.Name),
		URL:         j.JobURL,
		Location:    location,
		Remote:      remote,
		Description: StripHTML(j.Description),
		Tags:        []string{"hq:BR"},
		PostedAt:    boardParseTime(j.PublishedDate),
		Extra:       map[string]string{},
	}
	if j.WorkplaceType != "" {
		r.Extra["workplace_type"] = j.WorkplaceType
	}
	if j.Type != "" {
		r.Extra["gupy_type"] = j.Type
		if c, ok := gupyContract[j.Type]; ok {
			r.Extra["contract_hint"] = c
		}
	}
	if j.CareerPageURL != "" {
		r.Extra["career_page"] = j.CareerPageURL
	}
	return r
}

// gupySlug uses the career page subdomain (acme.gupy.io -> "acme"),
// falling back to a slug of the company name.
func gupySlug(careerURL, name string) string {
	if u, err := url.Parse(careerURL); err == nil {
		h := strings.ToLower(u.Hostname())
		if sub, ok := strings.CutSuffix(h, ".gupy.io"); ok && sub != "" && !strings.Contains(sub, ".") {
			return sub
		}
	}
	return boardSlug(name)
}
