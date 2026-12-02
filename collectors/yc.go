package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// YC discovers hiring companies from the community-maintained YC directory
// (yc-oss). It returns companies, not jobs: their ATS is detected later.
type YC struct {
	Client  *Client
	BaseURL string // default https://yc-oss.github.io

	// Optional filters (lowercase, any-of). Empty means no filter.
	Stages     []string // e.g. "early", "growth"
	Industries []string // matched against industries and tags
	Regions    []string // substring of regions / locations, e.g. "latin america"
}

// NewYC builds the YC discoverer. Params (comma separated, case
// insensitive): stage, industry, region.
func NewYC(src profile.Source, c *Client) (Discoverer, error) {
	if c == nil {
		return nil, errors.New("yc: nil client")
	}
	return &YC{
		Client:     c,
		BaseURL:    boardBase(src, "https://yc-oss.github.io"),
		Stages:     ycList(src.Params["stage"]),
		Industries: ycList(src.Params["industry"]),
		Regions:    ycList(src.Params["region"]),
	}, nil
}

func ycList(s string) []string {
	var out []string
	for v := range strings.SplitSeq(s, ",") {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// Name implements Discoverer.
func (y *YC) Name() string { return "yc" }

type ycCompany struct {
	Name         string       `json:"name"`
	Slug         string       `json:"slug"`
	Website      string       `json:"website"`
	AllLocations string       `json:"all_locations"`
	Batch        string       `json:"batch"`
	Stage        string       `json:"stage"`
	Status       string       `json:"status"`
	Industry     string       `json:"industry"`
	Industries   boardStrings `json:"industries"`
	Tags         boardStrings `json:"tags"`
	Regions      boardStrings `json:"regions"`
	IsHiring     bool         `json:"isHiring"`
}

// Discover implements Discoverer. Only companies with isHiring are kept.
func (y *YC) Discover(ctx context.Context) ([]model.Company, error) {
	body, err := y.Client.Get(ctx, strings.TrimRight(y.BaseURL, "/")+"/api/companies/all.json")
	if err != nil {
		return nil, fmt.Errorf("yc: %w", err)
	}
	var all []ycCompany
	if err := json.Unmarshal(body, &all); err != nil {
		return nil, fmt.Errorf("yc: decode: %w", err)
	}
	var out []model.Company
	for _, c := range all {
		if !c.IsHiring || c.Slug == "" || !y.keep(c) {
			continue
		}
		out = append(out, mapYC(c))
	}
	return out, nil
}

func (y *YC) keep(c ycCompany) bool {
	if len(y.Stages) > 0 && !ycAny(y.Stages, func(s string) bool { return strings.EqualFold(s, c.Stage) }) {
		return false
	}
	if len(y.Industries) > 0 {
		have := boardLowerAll(append(append([]string{c.Industry}, c.Industries...), c.Tags...))
		if !ycAny(y.Industries, func(s string) bool {
			return ycAny(have, func(h string) bool { return h == s })
		}) {
			return false
		}
	}
	if len(y.Regions) > 0 {
		hay := strings.ToLower(strings.Join(c.Regions, "|") + "|" + c.AllLocations)
		if !ycAny(y.Regions, func(s string) bool { return strings.Contains(hay, s) }) {
			return false
		}
	}
	return true
}

func ycAny(list []string, f func(string) bool) bool {
	for _, s := range list {
		if f(s) {
			return true
		}
	}
	return false
}

func mapYC(c ycCompany) model.Company {
	tags := []string{"yc"}
	if b := ycBatch(c.Batch); b != "" {
		tags = append(tags, b)
	}
	tags = append(tags, c.Stage)
	tags = append(tags, c.Industries...)
	if len(c.Industries) == 0 {
		tags = append(tags, c.Industry)
	}
	tags = append(tags, c.Tags...)
	tags = boardLowerAll(tags)
	loc := strings.ToLower(strings.Join(c.Regions, "|") + "|" + c.AllLocations)
	if strings.Contains(loc, "brazil") || strings.Contains(loc, "brasil") {
		tags = append(tags, "hq:BR")
	}
	return model.Company{
		ID:     c.Slug,
		Name:   strings.TrimSpace(c.Name),
		Domain: ycDomain(c.Website),
		Tags:   tags,
		Source: "yc",
	}
}

var reYCBatch = regexp.MustCompile(`(?i)^(winter|summer|fall|autumn|spring)\s+(?:\d\d)?(\d\d)$`)

// ycBatch normalizes "Winter 2024" or "W24" to "w24". Spring batches are
// "x" in YC's own short form.
func ycBatch(b string) string {
	b = strings.TrimSpace(b)
	if m := reYCBatch.FindStringSubmatch(b); m != nil {
		season := map[string]string{"winter": "w", "summer": "s", "fall": "f", "autumn": "f", "spring": "x"}[strings.ToLower(m[1])]
		return season + m[2]
	}
	return strings.ToLower(strings.ReplaceAll(b, " ", ""))
}

// ycDomain extracts the host from a website URL, without "www.".
func ycDomain(site string) string {
	site = strings.TrimSpace(site)
	if site == "" {
		return ""
	}
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}
