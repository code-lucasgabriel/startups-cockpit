package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Jobicy collects remote jobs from the public Jobicy Jobs API
// (https://jobi.cy/apidocs). No key is needed; the API returns jobs
// published in the last 7 days and can filter by the candidate's country,
// which also matches listings open to its region (LATAM) or to anywhere.
//
// Terms: Jobicy allows storing and reusing its listings as long as Jobicy is
// credited and every job keeps its link back to the Jobicy listing, which
// is what RawJob.URL holds. Rate limit: 30 requests per second per IP.
type Jobicy struct {
	Client     *Client
	BaseURL    string // default https://jobicy.com
	Geo        string // location slugs, comma separated, default "brazil"
	Industries string // category slugs, comma separated
	Tag        string // optional keyword filter
	PageSize   int    // default 100, the API maximum
	MaxPages   int    // default 5
}

// jobicyDefaultIndustries are the engineering categories: software
// engineering, data science, DevOps ("admin" in Jobicy), QA and security.
const jobicyDefaultIndustries = "engineering,data-science,admin,qa-testing,cybersecurity"

// NewJobicy builds the Jobicy collector. Params: geo, industry, tag,
// max_pages.
func NewJobicy(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("jobicy: nil client")
	}
	j := &Jobicy{
		Client:     c,
		BaseURL:    boardBase(src, "https://jobicy.com"),
		Geo:        jobicyList(src.Params["geo"], "brazil"),
		Industries: jobicyList(src.Params["industry"], jobicyDefaultIndustries),
		Tag:        strings.TrimSpace(src.Params["tag"]),
		PageSize:   100,
		MaxPages:   boardParamInt(src.Params, "max_pages", 5),
	}
	return j, nil
}

// jobicyList normalizes a comma separated slug list, falling back to def.
func jobicyList(s, def string) string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return def
	}
	return strings.Join(out, ",")
}

// Name implements Collector.
func (j *Jobicy) Name() string { return "jobicy" }

type jobicyResponse struct {
	NextCursor string      `json:"nextCursor"`
	HasMore    bool        `json:"hasMore"`
	Jobs       []jobicyJob `json:"jobs"`
}

type jobicyJob struct {
	ID             boardID      `json:"id"`
	URL            string       `json:"url"`
	JobTitle       string       `json:"jobTitle"`
	CompanySlug    string       `json:"companySlug"`
	CompanyName    string       `json:"companyName"`
	JobIndustry    boardStrings `json:"jobIndustry"`
	JobTypeSlugs   boardStrings `json:"jobTypeSlugs"`
	JobGeo         string       `json:"jobGeo"`
	JobLevel       string       `json:"jobLevel"`
	JobDescription string       `json:"jobDescription"`
	PubDate        string       `json:"pubDate"`
	SalaryMin      float64      `json:"salaryMin"`
	SalaryMax      float64      `json:"salaryMax"`
	SalaryCurrency string       `json:"salaryCurrency"`
	SalaryPeriod   string       `json:"salaryPeriod"`
}

// Fetch implements Collector. It follows nextCursor up to MaxPages and keeps
// each job once.
func (j *Jobicy) Fetch(ctx context.Context) ([]model.RawJob, error) {
	size := j.PageSize
	if size <= 0 || size > 100 {
		size = 100
	}
	var out []model.RawJob
	seen := map[boardID]bool{}
	cursor := ""
	for page := 0; page < max(j.MaxPages, 1); page++ {
		q := url.Values{}
		q.Set("count", strconv.Itoa(size))
		if j.Geo != "" {
			q.Set("geo", j.Geo)
		}
		if j.Industries != "" {
			q.Set("industry", j.Industries)
		}
		if j.Tag != "" {
			q.Set("tag", j.Tag)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		body, err := j.Client.Get(ctx, strings.TrimRight(j.BaseURL, "/")+"/api/jobs?"+q.Encode(), "Accept", "application/json")
		if err != nil {
			return out, fmt.Errorf("jobicy: %w", err)
		}
		var resp jobicyResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return out, fmt.Errorf("jobicy: decode: %w", err)
		}
		for _, job := range resp.Jobs {
			if job.ID == "" || seen[job.ID] {
				continue
			}
			seen[job.ID] = true
			out = append(out, mapJobicy(job))
		}
		cursor = resp.NextCursor
		if !resp.HasMore || cursor == "" || len(resp.Jobs) == 0 {
			break
		}
	}
	return out, nil
}

// jobicyPeriods maps Jobicy salary periods to the model's.
var jobicyPeriods = map[string]string{"yearly": "year", "annual": "year", "monthly": "month", "hourly": "hour"}

// reJobicyGeoSep matches the separators of jobGeo ("EMEA,  LATAM,  USA").
var reJobicyGeoSep = regexp.MustCompile(`\s*,\s*`)

func mapJobicy(j jobicyJob) model.RawJob {
	company := strings.TrimSpace(html.UnescapeString(j.CompanyName))
	slug := strings.TrimSpace(j.CompanySlug)
	if slug == "" {
		slug = boardSlug(company)
	}
	r := model.RawJob{
		Source:      "jobicy",
		ExternalID:  string(j.ID),
		Company:     company,
		CompanySlug: slug,
		Title:       strings.TrimSpace(html.UnescapeString(j.JobTitle)),
		URL:         j.URL,
		Location:    reJobicyGeoSep.ReplaceAllString(strings.TrimSpace(j.JobGeo), ", "),
		Remote:      true, // Jobicy only lists remote jobs
		Description: StripHTML(j.JobDescription),
		Tags:        boardLowerAll(j.JobIndustry),
		PostedAt:    boardParseTime(j.PubDate),
	}
	if p, ok := jobicyPeriods[strings.ToLower(strings.TrimSpace(j.SalaryPeriod))]; ok && (j.SalaryMin > 0 || j.SalaryMax > 0) {
		r.SalaryMin, r.SalaryMax = j.SalaryMin, j.SalaryMax
		r.SalaryCurr = strings.ToUpper(strings.TrimSpace(j.SalaryCurrency))
		r.SalaryPeriod = p
	}
	extra := map[string]string{}
	extra = atsPutExtra(extra, "job_type", strings.Join(j.JobTypeSlugs, ","))
	if lvl := strings.TrimSpace(j.JobLevel); lvl != "" && !strings.EqualFold(lvl, "any") {
		extra["level"] = lvl
	}
	if r.SalaryPeriod == "" && (j.SalaryMin > 0 || j.SalaryMax > 0) {
		extra = atsPutExtra(extra, "salary_period", j.SalaryPeriod)
	}
	if len(extra) > 0 {
		r.Extra = extra
	}
	return r
}
