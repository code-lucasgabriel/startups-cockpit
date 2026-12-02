package collectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Lever API bases. Companies hosted in the EU only answer on the EU base.
const (
	LeverBaseURL   = "https://api.lever.co"
	LeverEUBaseURL = "https://api.eu.lever.co"
)

// Lever collects jobs from Lever postings, one company handle per slug.
// Fetch returns the jobs of every company that answered, plus a joined
// *SlugError for each one that failed. The shared Client spaces requests to
// api.lever.co by one second, as Lever asks.
type Lever struct {
	Client  *Client
	BaseURL string // defaults to LeverBaseURL
	Slugs   []string
}

func newLever(src profile.Source, c *Client) (Collector, error) {
	def := LeverBaseURL
	switch strings.ToLower(strings.TrimSpace(src.Params["region"])) {
	case "", "global", "us":
	case "eu":
		def = LeverEUBaseURL
	default:
		return nil, fmt.Errorf("lever: unknown region %q (want \"eu\" or empty)", src.Params["region"])
	}
	return &Lever{Client: c, BaseURL: atsBaseURL(src, def), Slugs: src.Slugs}, nil
}

// Name implements Collector.
func (l *Lever) Name() string { return "lever" }

// Fetch implements Collector.
func (l *Lever) Fetch(ctx context.Context) ([]model.RawJob, error) {
	return atsFetchAll(ctx, l.Name(), l.Client, l.Slugs, l.fetchCompany)
}

func (l *Lever) base() string {
	if l.BaseURL == "" {
		return LeverBaseURL
	}
	return strings.TrimRight(l.BaseURL, "/")
}

type leverPosting struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	HostedURL  string `json:"hostedUrl"`
	Categories struct {
		Location     string   `json:"location"`
		AllLocations []string `json:"allLocations"`
		Commitment   string   `json:"commitment"`
		Team         string   `json:"team"`
		Department   string   `json:"department"`
	} `json:"categories"`
	Country          string `json:"country"`
	WorkplaceType    string `json:"workplaceType"`
	DescriptionPlain string `json:"descriptionPlain"`
	Lists            []struct {
		Text    string `json:"text"`
		Content string `json:"content"`
	} `json:"lists"`
	AdditionalPlain string `json:"additionalPlain"`
	SalaryRange     *struct {
		Min      float64 `json:"min"`
		Max      float64 `json:"max"`
		Currency string  `json:"currency"`
		Interval string  `json:"interval"`
	} `json:"salaryRange"`
	SalaryDescriptionPlain string `json:"salaryDescriptionPlain"`
	CreatedAt              int64  `json:"createdAt"`
}

func (l *Lever) fetchCompany(ctx context.Context, company string) ([]model.RawJob, error) {
	u := fmt.Sprintf("%s/v0/postings/%s?mode=json", l.base(), url.PathEscape(company))
	body, err := l.Client.Get(ctx, u)
	if err != nil {
		return nil, err
	}
	var ps []leverPosting
	if err := json.Unmarshal(body, &ps); err != nil {
		return nil, fmt.Errorf("decode postings: %w", err)
	}
	jobs := make([]model.RawJob, 0, len(ps))
	for _, p := range ps {
		jobs = append(jobs, leverToRaw(p, company))
	}
	return jobs, nil
}

// leverPeriods maps Lever salary intervals to model periods. Other
// intervals (per-week, per-day, one-time) keep only the raw text.
var leverPeriods = map[string]string{
	"per-year-salary":  "year",
	"per-month-salary": "month",
	"per-hour-wage":    "hour",
}

func leverToRaw(p leverPosting, company string) model.RawJob {
	loc := atsJoinLocations(p.Categories.Location, p.Categories.AllLocations...)
	r := model.RawJob{
		Source:      "lever",
		ExternalID:  p.ID,
		Company:     company,
		CompanySlug: company,
		Title:       strings.TrimSpace(p.Text),
		URL:         p.HostedURL,
		Location:    loc,
		Remote:      strings.EqualFold(p.WorkplaceType, "remote") || atsContainsRemote(loc),
		Description: leverDescription(p),
		SalaryText:  strings.TrimSpace(p.SalaryDescriptionPlain),
	}
	if p.CreatedAt > 0 {
		r.PostedAt = time.UnixMilli(p.CreatedAt).UTC()
	}
	if s := p.SalaryRange; s != nil {
		if period, ok := leverPeriods[s.Interval]; ok && (s.Min > 0 || s.Max > 0) {
			r.SalaryMin, r.SalaryMax = s.Min, s.Max
			r.SalaryCurr = strings.ToUpper(s.Currency)
			r.SalaryPeriod = period
		} else {
			r.Extra = atsPutExtra(r.Extra, "salary_interval", s.Interval)
		}
	}
	r.Extra = atsPutExtra(r.Extra, "commitment", p.Categories.Commitment)
	r.Extra = atsPutExtra(r.Extra, "team", p.Categories.Team)
	r.Extra = atsPutExtra(r.Extra, "department", p.Categories.Department)
	r.Extra = atsPutExtra(r.Extra, "workplace_type", p.WorkplaceType)
	r.Extra = atsPutExtra(r.Extra, "country", p.Country)
	return r
}

// leverDescription joins the plain description, each list (heading plus
// HTML items stripped) and the plain closing text.
func leverDescription(p leverPosting) string {
	parts := []string{strings.TrimSpace(p.DescriptionPlain)}
	for _, l := range p.Lists {
		parts = append(parts, strings.TrimSpace(strings.TrimSpace(l.Text)+"\n"+StripHTML(l.Content)))
	}
	parts = append(parts, strings.TrimSpace(p.AdditionalPlain))
	var out []string
	for _, s := range parts {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n\n")
}
