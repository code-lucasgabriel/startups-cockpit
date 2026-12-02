package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Himalayas collects remote jobs from the Himalayas search API, filtered by
// the country the candidate lives in.
//
// Terms: Himalayas forbids redistributing its listings to third parties.
// This collector is for personal use only; never publish or re-serve the
// jobs it returns.
type Himalayas struct {
	Client   *Client
	BaseURL  string // default https://himalayas.app
	Country  string // ISO alpha-2, default "BR"
	MaxPages int    // default 5
}

// NewHimalayas builds the Himalayas collector. Params: country, max_pages.
func NewHimalayas(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("himalayas: nil client")
	}
	h := &Himalayas{Client: c, BaseURL: boardBase(src, "https://himalayas.app"), Country: "BR", MaxPages: 5}
	if v := src.Params["country"]; v != "" {
		h.Country = v
	}
	h.MaxPages = boardParamInt(src.Params, "max_pages", h.MaxPages)
	return h, nil
}

// Name implements Collector.
func (h *Himalayas) Name() string { return "himalayas" }

type himalayasResponse struct {
	Offset     int            `json:"offset"`
	Limit      int            `json:"limit"`
	TotalCount int            `json:"totalCount"`
	Jobs       []himalayasJob `json:"jobs"`
}

type himalayasJob struct {
	Title                string       `json:"title"`
	CompanyName          string       `json:"companyName"`
	CompanySlug          string       `json:"companySlug"`
	EmploymentType       string       `json:"employmentType"`
	MinSalary            float64      `json:"minSalary"`
	MaxSalary            float64      `json:"maxSalary"`
	SalaryPeriod         string       `json:"salaryPeriod"` // annual | monthly | hourly
	Currency             string       `json:"currency"`     // ISO code, may be null
	Seniority            boardStrings `json:"seniority"`
	LocationRestrictions boardStrings `json:"locationRestrictions"`
	TimezoneRestrictions boardStrings `json:"timezoneRestrictions"`
	Categories           boardStrings `json:"categories"`
	Description          string       `json:"description"`
	PubDate              int64        `json:"pubDate"`
	ApplicationLink      string       `json:"applicationLink"`
	GUID                 string       `json:"guid"`
}

// Fetch implements Collector. Search results come 20 to a page and the API
// pages with ?page=N (1-based; offset is ignored), so it requests pages until
// the total count or MaxPages is reached. A page that brings no job not seen
// before also stops the loop, as a guard against an API that ignores paging.
func (h *Himalayas) Fetch(ctx context.Context) ([]model.RawJob, error) {
	var out []model.RawJob
	seen := map[string]bool{}
	got := 0
	for page := 1; page <= max(h.MaxPages, 1); page++ {
		q := url.Values{}
		q.Set("country", h.Country)
		if page > 1 {
			q.Set("page", strconv.Itoa(page))
		}
		body, err := h.Client.Get(ctx, strings.TrimRight(h.BaseURL, "/")+"/jobs/api/search?"+q.Encode())
		if err != nil {
			return out, fmt.Errorf("himalayas: %w", err)
		}
		var resp himalayasResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return out, fmt.Errorf("himalayas: decode: %w", err)
		}
		fresh := 0
		for _, j := range resp.Jobs {
			r := h.mapJob(j)
			if seen[r.ExternalID] {
				continue
			}
			seen[r.ExternalID] = true
			out = append(out, r)
			fresh++
		}
		got += len(resp.Jobs)
		if len(resp.Jobs) == 0 || fresh == 0 || resp.TotalCount == 0 || got >= resp.TotalCount {
			break
		}
	}
	return out, nil
}

func (h *Himalayas) mapJob(j himalayasJob) model.RawJob {
	link := j.ApplicationLink
	if link == "" {
		link = j.GUID
	}
	id := j.GUID
	if id == "" {
		id = j.ApplicationLink
	}
	r := model.RawJob{
		Source:      "himalayas",
		ExternalID:  id,
		Company:     j.CompanyName,
		CompanySlug: j.CompanySlug,
		Title:       strings.TrimSpace(j.Title),
		URL:         link,
		Location:    strings.Join(j.LocationRestrictions, ", "),
		Remote:      true, // Himalayas only lists remote jobs
		Description: StripHTML(j.Description),
		SalaryMin:   j.MinSalary,
		SalaryMax:   j.MaxSalary,
		Tags:        boardLowerAll(j.Categories),
		Extra:       map[string]string{},
	}
	if r.CompanySlug == "" {
		r.CompanySlug = boardSlug(j.CompanyName)
	}
	if j.MinSalary > 0 || j.MaxSalary > 0 {
		// A null currency or an unknown period stays empty, so normalize
		// reads it from the text or infers it from the amount.
		r.SalaryCurr = strings.ToUpper(strings.TrimSpace(j.Currency))
		r.SalaryPeriod = himalayasPeriod(j.SalaryPeriod)
	}
	if j.PubDate > 0 {
		r.PostedAt = time.Unix(j.PubDate, 0).UTC()
	}
	if len(j.TimezoneRestrictions) > 0 {
		r.Extra["timezones"] = strings.Join(j.TimezoneRestrictions, ", ")
	}
	if len(j.Seniority) > 0 {
		r.Extra["seniority"] = strings.Join(j.Seniority, ", ")
	}
	if j.EmploymentType != "" {
		r.Extra["employment_type"] = j.EmploymentType
	}
	if j.GUID != "" && j.GUID != link {
		r.Extra["listing_url"] = j.GUID
	}
	if len(r.Extra) == 0 {
		r.Extra = nil
	}
	return r
}

// himalayasPeriod maps the API's salaryPeriod (annual, monthly, hourly) to
// year | month | hour, or "" for a spelling it does not know.
func himalayasPeriod(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "annual", "annually", "yearly", "year":
		return "year"
	case "monthly", "month":
		return "month"
	case "hourly", "hour":
		return "hour"
	}
	return ""
}

// ---- helpers shared by the board collectors (prefixed to avoid clashes) ----

// boardStrings decodes a JSON array whose items are strings, numbers or
// objects with a name-like field; it also accepts a single string.
type boardStrings []string

func (b *boardStrings) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if single != "" {
			*b = boardStrings{single}
		}
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	out := boardStrings{}
	for _, it := range items {
		var s string
		if err := json.Unmarshal(it, &s); err == nil {
			if s != "" {
				out = append(out, s)
			}
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(it, &obj); err == nil {
			for _, k := range []string{"name", "label", "value", "alpha2"} {
				if v, ok := obj[k].(string); ok && v != "" {
					out = append(out, v)
					break
				}
			}
			continue
		}
		out = append(out, strings.Trim(string(it), `"`))
	}
	*b = out
	return nil
}

// boardID decodes an id that may be a JSON string or number.
type boardID string

func (b *boardID) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*b = boardID(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return err
	}
	*b = boardID(n.String())
	return nil
}

// boardParamInt reads a positive int param, falling back to def.
func boardParamInt(params map[string]string, key string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(params[key])); err == nil && v > 0 {
		return v
	}
	return def
}

// boardParseTime parses the date formats the boards use. Zero on failure.
func boardParseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02T15:04:05.000Z", time.RFC1123Z, time.RFC1123, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// boardSlug lowercases s and keeps letters and digits, joined by dashes.
func boardSlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		} else {
			dash = true
		}
	}
	return b.String()
}

// boardLowerAll lowercases and trims every item, dropping empties and
// duplicates. Returns nil for no items.
func boardLowerAll(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// boardBase returns src.Params["base_url"] (trailing slash trimmed) when set,
// else def. It lets tests and mirrors point a board collector elsewhere.
func boardBase(src profile.Source, def string) string {
	if b := strings.TrimRight(strings.TrimSpace(src.Params["base_url"]), "/"); b != "" {
		return b
	}
	return def
}
