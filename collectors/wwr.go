package collectors

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// WWR collects jobs from the We Work Remotely RSS feeds.
//
// Terms: free to use with attribution; every job keeps its WWR link.
type WWR struct {
	Client  *Client
	BaseURL string   // default https://weworkremotely.com
	Feeds   []string // full feed URLs; empty means the all-jobs feed
}

// NewWWR builds the WWR collector. Params: feed (one or more full feed URLs,
// comma separated) or category (slug, e.g.
// "remote-back-end-programming-jobs", comma separated).
func NewWWR(src profile.Source, c *Client) (Collector, error) {
	if c == nil {
		return nil, errors.New("wwr: nil client")
	}
	w := &WWR{Client: c, BaseURL: boardBase(src, "https://weworkremotely.com")}
	for f := range strings.SplitSeq(src.Params["feed"], ",") {
		if f = strings.TrimSpace(f); f != "" {
			w.Feeds = append(w.Feeds, f)
		}
	}
	for cat := range strings.SplitSeq(src.Params["category"], ",") {
		if cat = strings.TrimSpace(cat); cat != "" {
			w.Feeds = append(w.Feeds, w.BaseURL+"/categories/"+cat+".rss")
		}
	}
	return w, nil
}

// Name implements Collector.
func (w *WWR) Name() string { return "wwr" }

type wwrRSS struct {
	Items []wwrItem `xml:"channel>item"`
}

type wwrItem struct {
	Title       string `xml:"title"`
	Region      string `xml:"region"`
	Country     string `xml:"country"`
	Category    string `xml:"category"`
	Type        string `xml:"type"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	GUID        string `xml:"guid"`
	Link        string `xml:"link"`
}

// Fetch implements Collector. Jobs that show up in several feeds are kept
// once.
func (w *WWR) Fetch(ctx context.Context) ([]model.RawJob, error) {
	feeds := w.Feeds
	if len(feeds) == 0 {
		feeds = []string{strings.TrimRight(w.BaseURL, "/") + "/remote-jobs.rss"}
	}
	var out []model.RawJob
	seen := map[string]bool{}
	for _, f := range feeds {
		body, err := w.Client.Get(ctx, f, "Accept", "application/rss+xml")
		if err != nil {
			return out, fmt.Errorf("wwr: %w", err)
		}
		var feed wwrRSS
		dec := xml.NewDecoder(bytes.NewReader(body))
		dec.Strict = false
		if err := dec.Decode(&feed); err != nil {
			return out, fmt.Errorf("wwr: decode: %w", err)
		}
		for _, it := range feed.Items {
			j := mapWWR(it)
			if j.ExternalID == "" || seen[j.ExternalID] {
				continue
			}
			seen[j.ExternalID] = true
			out = append(out, j)
		}
	}
	return out, nil
}

// splitWWRTitle splits "Company: Role". Without a colon the whole title is
// the role.
func splitWWRTitle(t string) (company, role string) {
	t = strings.TrimSpace(t)
	if c, r, ok := strings.Cut(t, ":"); ok {
		return strings.TrimSpace(c), strings.TrimSpace(r)
	}
	return "", t
}

func mapWWR(it wwrItem) model.RawJob {
	company, role := splitWWRTitle(it.Title)
	link := strings.TrimSpace(it.Link)
	id := strings.TrimSpace(it.GUID)
	if id == "" {
		id = link
	}
	if link == "" {
		link = id
	}
	loc := strings.TrimSpace(it.Region)
	if c := strings.TrimSpace(it.Country); c != "" {
		if loc != "" {
			loc += "; "
		}
		loc += c
	}
	r := model.RawJob{
		Source:      "wwr",
		ExternalID:  id,
		Company:     company,
		CompanySlug: boardSlug(company),
		Title:       role,
		URL:         link,
		Location:    loc,
		Remote:      true,
		Description: StripHTML(it.Description),
		PostedAt:    boardParseTime(it.PubDate),
		Extra:       map[string]string{"attribution": "We Work Remotely"},
	}
	if it.Category != "" {
		r.Tags = boardLowerAll([]string{it.Category})
	}
	if it.Type != "" {
		r.Extra["job_type"] = strings.TrimSpace(it.Type)
	}
	return r
}
