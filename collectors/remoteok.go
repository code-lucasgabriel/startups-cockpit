package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// RemoteOK collects jobs from the RemoteOK public API.
//
// Terms: RemoteOK requires attribution and a link back to the listing, so
// URL always points at the RemoteOK page and Extra["attribution"] names it.
type RemoteOK struct {
	Client  *Client
	BaseURL string // default https://remoteok.com
}

// NewRemoteOK builds the RemoteOK collector.
func NewRemoteOK(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("remoteok: nil client")
	}
	return &RemoteOK{Client: c, BaseURL: boardBase(src, "https://remoteok.com")}, nil
}

// Name implements Collector.
func (r *RemoteOK) Name() string { return "remoteok" }

type remoteOKJob struct {
	Legal       string       `json:"legal"`
	ID          boardID      `json:"id"`
	Slug        string       `json:"slug"`
	Company     string       `json:"company"`
	Position    string       `json:"position"`
	Tags        boardStrings `json:"tags"`
	Location    string       `json:"location"`
	SalaryMin   float64      `json:"salary_min"`
	SalaryMax   float64      `json:"salary_max"`
	Description string       `json:"description"`
	URL         string       `json:"url"`
	ApplyURL    string       `json:"apply_url"`
	Date        string       `json:"date"`
}

// Fetch implements Collector. The first array element is a legal notice
// and is skipped.
func (r *RemoteOK) Fetch(ctx context.Context) ([]model.RawJob, error) {
	body, err := r.Client.Get(ctx, strings.TrimRight(r.BaseURL, "/")+"/api", "Accept", "application/json")
	if err != nil {
		return nil, fmt.Errorf("remoteok: %w", err)
	}
	var items []remoteOKJob
	if err := json.Unmarshal(body, &items); err != nil {
		return nil, fmt.Errorf("remoteok: decode: %w", err)
	}
	out := make([]model.RawJob, 0, len(items))
	for _, j := range items {
		if j.Legal != "" || j.ID == "" || j.Position == "" {
			continue // legal notice or malformed entry
		}
		out = append(out, mapRemoteOK(j))
	}
	return out, nil
}

func mapRemoteOK(j remoteOKJob) model.RawJob {
	r := model.RawJob{
		Source:      "remoteok",
		ExternalID:  string(j.ID),
		Company:     strings.TrimSpace(j.Company),
		CompanySlug: boardSlug(j.Company),
		Title:       strings.TrimSpace(j.Position),
		URL:         j.URL,
		Location:    strings.TrimSpace(j.Location),
		Remote:      true,
		Description: StripHTML(j.Description),
		Tags:        boardLowerAll(j.Tags),
		PostedAt:    boardParseTime(j.Date),
		Extra:       map[string]string{"attribution": "Remote OK"},
	}
	if j.SalaryMin > 0 || j.SalaryMax > 0 {
		r.SalaryMin, r.SalaryMax = j.SalaryMin, j.SalaryMax
		r.SalaryCurr, r.SalaryPeriod = "USD", "year"
	}
	if j.Slug != "" {
		r.Extra["slug"] = j.Slug
	}
	if j.ApplyURL != "" {
		r.Extra["apply_url"] = j.ApplyURL
	}
	return r
}
