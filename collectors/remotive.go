package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Remotive collects remote jobs from the Remotive public API.
//
// Terms: like Himalayas, Remotive forbids redistributing its listings.
// Personal use only, and every job keeps its link back to Remotive.
type Remotive struct {
	Client   *Client
	BaseURL  string // default https://remotive.com
	Category string // optional, e.g. "software-dev"
}

// NewRemotive builds the Remotive collector. Params: category.
func NewRemotive(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("remotive: nil client")
	}
	return &Remotive{Client: c, BaseURL: boardBase(src, "https://remotive.com"), Category: src.Params["category"]}, nil
}

// Name implements Collector.
func (r *Remotive) Name() string { return "remotive" }

type remotiveResponse struct {
	Jobs []remotiveJob `json:"jobs"`
}

type remotiveJob struct {
	ID                        boardID      `json:"id"`
	URL                       string       `json:"url"`
	Title                     string       `json:"title"`
	CompanyName               string       `json:"company_name"`
	Category                  string       `json:"category"`
	Tags                      boardStrings `json:"tags"`
	JobType                   string       `json:"job_type"`
	PublicationDate           string       `json:"publication_date"`
	CandidateRequiredLocation string       `json:"candidate_required_location"`
	Salary                    string       `json:"salary"`
	Description               string       `json:"description"`
}

// Fetch implements Collector.
func (r *Remotive) Fetch(ctx context.Context) ([]model.RawJob, error) {
	u := strings.TrimRight(r.BaseURL, "/") + "/api/remote-jobs"
	if r.Category != "" {
		u += "?category=" + url.QueryEscape(r.Category)
	}
	body, err := r.Client.Get(ctx, u)
	if err != nil {
		return nil, fmt.Errorf("remotive: %w", err)
	}
	var resp remotiveResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("remotive: decode: %w", err)
	}
	out := make([]model.RawJob, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		out = append(out, mapRemotive(j))
	}
	return out, nil
}

func mapRemotive(j remotiveJob) model.RawJob {
	tags := boardLowerAll(j.Tags)
	r := model.RawJob{
		Source:      "remotive",
		ExternalID:  string(j.ID),
		Company:     j.CompanyName,
		CompanySlug: boardSlug(j.CompanyName),
		Title:       strings.TrimSpace(j.Title),
		URL:         j.URL,
		Location:    strings.TrimSpace(j.CandidateRequiredLocation),
		Remote:      true, // Remotive only lists remote jobs
		Description: StripHTML(j.Description),
		SalaryText:  strings.TrimSpace(j.Salary),
		Tags:        tags,
		PostedAt:    boardParseTime(j.PublicationDate),
	}
	extra := map[string]string{}
	if j.JobType != "" {
		extra["job_type"] = j.JobType
	}
	if j.Category != "" {
		extra["category"] = j.Category
	}
	if len(extra) > 0 {
		r.Extra = extra
	}
	return r
}
