package collectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// AshbyBaseURL is the public Ashby posting API.
const AshbyBaseURL = "https://api.ashbyhq.com"

// Ashby collects jobs from Ashby job boards, one board name per slug, with
// structured compensation. Unlisted jobs (isListed=false) are skipped. Fetch
// returns the jobs of every board that answered, plus a joined *SlugError for
// each board that failed.
type Ashby struct {
	Client  *Client
	BaseURL string // defaults to AshbyBaseURL
	Slugs   []string
}

func newAshby(src profile.Source, c *Client) (Collector, error) {
	return &Ashby{Client: c, BaseURL: atsBaseURL(src, AshbyBaseURL), Slugs: src.Slugs}, nil
}

// Name implements Collector.
func (a *Ashby) Name() string { return "ashby" }

// Fetch implements Collector.
func (a *Ashby) Fetch(ctx context.Context) ([]model.RawJob, error) {
	return atsFetchAll(ctx, a.Name(), a.Client, a.Slugs, a.fetchBoard)
}

func (a *Ashby) base() string {
	if a.BaseURL == "" {
		return AshbyBaseURL
	}
	return strings.TrimRight(a.BaseURL, "/")
}

type ashbyComponent struct {
	CompensationType string   `json:"compensationType"`
	Interval         string   `json:"interval"`
	CurrencyCode     string   `json:"currencyCode"`
	MinValue         *float64 `json:"minValue"`
	MaxValue         *float64 `json:"maxValue"`
}

type ashbyJob struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	Department         string `json:"department"`
	Team               string `json:"team"`
	EmploymentType     string `json:"employmentType"`
	Location           string `json:"location"`
	SecondaryLocations []struct {
		Location string `json:"location"`
	} `json:"secondaryLocations"`
	PublishedAt      string `json:"publishedAt"`
	IsListed         *bool  `json:"isListed"`
	IsRemote         bool   `json:"isRemote"`
	WorkplaceType    string `json:"workplaceType"`
	JobURL           string `json:"jobUrl"`
	DescriptionHTML  string `json:"descriptionHtml"`
	DescriptionPlain string `json:"descriptionPlain"`
	Compensation     *struct {
		CompensationTierSummary             string           `json:"compensationTierSummary"`
		ScrapeableCompensationSalarySummary string           `json:"scrapeableCompensationSalarySummary"`
		SummaryComponents                   []ashbyComponent `json:"summaryComponents"`
	} `json:"compensation"`
}

type ashbyResponse struct {
	Jobs []ashbyJob `json:"jobs"`
}

func (a *Ashby) fetchBoard(ctx context.Context, name string) ([]model.RawJob, error) {
	u := fmt.Sprintf("%s/posting-api/job-board/%s?includeCompensation=true", a.base(), url.PathEscape(name))
	body, err := a.Client.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp ashbyResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode job board: %w", err)
	}
	jobs := make([]model.RawJob, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		if j.IsListed != nil && !*j.IsListed {
			continue
		}
		jobs = append(jobs, ashbyToRaw(j, name))
	}
	return jobs, nil
}

var ashbyPeriods = map[string]string{
	"1 YEAR":  "year",
	"1 MONTH": "month",
	"1 HOUR":  "hour",
}

func ashbyToRaw(j ashbyJob, board string) model.RawJob {
	more := make([]string, 0, len(j.SecondaryLocations))
	for _, s := range j.SecondaryLocations {
		more = append(more, s.Location)
	}
	loc := atsJoinLocations(j.Location, more...)
	desc := strings.TrimSpace(j.DescriptionPlain)
	if desc == "" {
		desc = StripHTML(j.DescriptionHTML)
	}
	r := model.RawJob{
		Source:      "ashby",
		ExternalID:  j.ID,
		Company:     board,
		CompanySlug: board,
		Title:       strings.TrimSpace(j.Title),
		URL:         j.JobURL,
		Location:    loc,
		Remote:      j.IsRemote || strings.EqualFold(j.WorkplaceType, "remote") || atsContainsRemote(loc),
		Description: desc,
		PostedAt:    atsParseTime(j.PublishedAt),
	}
	if c := j.Compensation; c != nil {
		r.SalaryText = strings.TrimSpace(c.CompensationTierSummary)
		if r.SalaryText == "" {
			r.SalaryText = strings.TrimSpace(c.ScrapeableCompensationSalarySummary)
		}
		ashbySalary(&r, c.SummaryComponents)
	}
	r.Extra = atsPutExtra(r.Extra, "department", j.Department)
	r.Extra = atsPutExtra(r.Extra, "team", j.Team)
	r.Extra = atsPutExtra(r.Extra, "employment_type", j.EmploymentType)
	r.Extra = atsPutExtra(r.Extra, "workplace_type", j.WorkplaceType)
	return r
}

// ashbySalary fills the structured salary from the first "Salary" component
// with a known interval and at least one bound. Equity, bonus and
// commission components are ignored.
func ashbySalary(r *model.RawJob, comps []ashbyComponent) {
	for _, c := range comps {
		if !strings.EqualFold(c.CompensationType, "Salary") {
			continue
		}
		period, ok := ashbyPeriods[strings.ToUpper(strings.TrimSpace(c.Interval))]
		if !ok || (c.MinValue == nil && c.MaxValue == nil) {
			continue
		}
		if c.MinValue != nil {
			r.SalaryMin = *c.MinValue
		}
		if c.MaxValue != nil {
			r.SalaryMax = *c.MaxValue
		}
		r.SalaryCurr = strings.ToUpper(c.CurrencyCode)
		r.SalaryPeriod = period
		return
	}
}
