package collectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// ErrNoATS means no candidate slug answered on any supported ATS.
var ErrNoATS = errors.New("no ATS board found")

// ATSBases holds the API base URL of each ATS probed by DetectATS. Empty
// fields use the public defaults; tests point them at an httptest server.
type ATSBases struct {
	Greenhouse string
	Lever      string
	Ashby      string
}

func (b ATSBases) orDefault() ATSBases {
	if b.Greenhouse == "" {
		b.Greenhouse = GreenhouseBaseURL
	}
	if b.Lever == "" {
		b.Lever = LeverBaseURL
	}
	if b.Ashby == "" {
		b.Ashby = AshbyBaseURL
	}
	b.Greenhouse = strings.TrimRight(b.Greenhouse, "/")
	b.Lever = strings.TrimRight(b.Lever, "/")
	b.Ashby = strings.TrimRight(b.Ashby, "/")
	return b
}

type atsProbe struct {
	ats   string
	url   func(b ATSBases, slug string) string
	valid func(body []byte) bool
}

// atsProbes lists the probes in detection order. Each hits the cheapest
// public endpoint of the ATS and checks the JSON shape of the answer.
var atsProbes = []atsProbe{
	{
		ats: "greenhouse",
		url: func(b ATSBases, s string) string {
			return b.Greenhouse + "/v1/boards/" + url.PathEscape(s) + "/jobs"
		},
		valid: func(body []byte) bool {
			var v struct {
				Jobs *[]json.RawMessage `json:"jobs"`
			}
			return json.Unmarshal(body, &v) == nil && v.Jobs != nil
		},
	},
	{
		ats: "lever",
		url: func(b ATSBases, s string) string {
			return b.Lever + "/v0/postings/" + url.PathEscape(s) + "?mode=json&limit=1"
		},
		valid: func(body []byte) bool {
			var v []json.RawMessage
			return json.Unmarshal(body, &v) == nil
		},
	},
	{
		ats: "ashby",
		url: func(b ATSBases, s string) string {
			return b.Ashby + "/posting-api/job-board/" + url.PathEscape(s)
		},
		valid: func(body []byte) bool {
			var v struct {
				Jobs *[]json.RawMessage `json:"jobs"`
			}
			return json.Unmarshal(body, &v) == nil && v.Jobs != nil
		},
	},
}

// DetectATS finds which ATS hosts a company's board. For each candidate slug,
// in order, it probes Greenhouse, then Lever, then Ashby, and returns the
// first that answers 200 with the expected JSON shape. 404s and wrong shapes
// are skipped quietly. If nothing matches it returns ErrNoATS, joined with
// any other errors seen (network, 5xx), which make the answer inconclusive.
// A cancelled context aborts at once.
func DetectATS(ctx context.Context, c *Client, slugCandidates []string, bases ATSBases) (ats, slug string, err error) {
	if c == nil {
		return "", "", errors.New("detect ATS: nil client")
	}
	b := bases.orDefault()
	var errs []error
	for _, s := range slugCandidates {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		for _, p := range atsProbes {
			body, err := c.Get(ctx, p.url(b, s))
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", "", ctxErr
			}
			if err != nil {
				if !IsNotFound(err) {
					errs = append(errs, fmt.Errorf("%s %s: %w", p.ats, s, err))
				}
				continue
			}
			if p.valid(body) {
				return p.ats, s, nil
			}
		}
	}
	return "", "", errors.Join(append([]error{ErrNoATS}, errs...)...)
}

// DetectCompany runs DetectATS for a company and fills its ATS and ATSSlug.
// A slug already on the company is tried first, then SlugCandidates of its
// name and domain. On failure the company is left untouched.
func DetectCompany(ctx context.Context, c *Client, company *model.Company, bases ATSBases) error {
	if company == nil {
		return errors.New("detect ATS: nil company")
	}
	cands := SlugCandidates(company.Name, company.Domain)
	if s := strings.ToLower(strings.TrimSpace(company.ATSSlug)); s != "" {
		cands = atsDedup(append([]string{s}, cands...))
	}
	if len(cands) == 0 {
		return fmt.Errorf("detect ATS for %q: no slug candidates", company.Name)
	}
	ats, slug, err := DetectATS(ctx, c, cands, bases)
	if err != nil {
		return fmt.Errorf("detect ATS for %q: %w", company.Name, err)
	}
	company.ATS, company.ATSSlug = ats, slug
	return nil
}

// SlugCandidates guesses board slugs from a company name and domain, most
// likely first: the domain's main label, then the name with words glued, then
// the name hyphenated. Everything is lowercased and folded to ASCII, legal
// suffixes (Inc, LLC, Ltda, ...) are dropped and repeats removed.
//
//	SlugCandidates("Acme Labs", "acme.io") == []string{"acme", "acmelabs", "acme-labs"}
func SlugCandidates(name, domain string) []string {
	var out []string
	if label := domainLabel(domain); label != "" {
		out = append(out, label)
		if strings.Contains(label, "-") {
			out = append(out, strings.ReplaceAll(label, "-", ""))
		}
	}
	words := nameWords(name)
	if len(words) > 0 {
		out = append(out, strings.Join(words, ""))
		if len(words) > 1 {
			out = append(out, strings.Join(words, "-"))
		}
	}
	return atsDedup(out)
}

var legalSuffixes = map[string]bool{
	"inc": true, "llc": true, "ltd": true, "ltda": true, "corp": true, "corporation": true,
	"sa": true, "gmbh": true, "plc": true, "bv": true, "srl": true, "me": true, "eireli": true,
}

// nameWords folds the name to lowercase ASCII and splits it into words,
// dropping trailing legal suffixes. Dots inside a word are removed first so
// "S.A." and "Inc." become "sa" and "inc".
func nameWords(name string) []string {
	s := strings.ReplaceAll(foldASCII(name), ".", "")
	words := strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for len(words) > 1 && legalSuffixes[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return words
}

// secondLevel are labels that sit under a country code TLD (acme.com.br).
var secondLevel = map[string]bool{"com": true, "co": true, "org": true, "net": true, "gov": true, "edu": true, "ac": true}

// domainLabel returns the main label of a domain or URL:
// "https://www.jobs.acme.com.br/x" -> "acme".
func domainLabel(domain string) string {
	d := foldASCII(strings.TrimSpace(domain))
	if d == "" {
		return ""
	}
	if i := strings.Index(d, "://"); i >= 0 {
		d = d[i+3:]
	}
	if i := strings.IndexAny(d, "/?#:"); i >= 0 {
		d = d[:i]
	}
	labels := strings.FieldsFunc(d, func(r rune) bool { return r == '.' })
	if n := len(labels); n >= 2 {
		tld := labels[n-1]
		labels = labels[:n-1]
		// acme.com.br: "com" sits under a country code TLD.
		if n := len(labels); n >= 2 && len(tld) == 2 && secondLevel[labels[n-1]] {
			labels = labels[:n-1]
		}
	}
	if len(labels) == 0 {
		return ""
	}
	label := labels[len(labels)-1]
	label = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return -1
	}, label)
	return strings.Trim(label, "-")
}

var asciiFold = map[rune]string{
	'á': "a", 'à': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'ā': "a",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'ē': "e",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ī': "i",
	'ó': "o", 'ò': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'ō': "o",
	'ú': "u", 'ù': "u", 'û': "u", 'ü': "u", 'ū': "u",
	'ç': "c", 'ñ': "n", 'ý': "y", 'ÿ': "y", 'ß': "ss", 'æ': "ae", 'œ': "oe",
}

// foldASCII lowercases s and replaces common Latin accented letters with
// their ASCII base. Other non-ASCII runes are kept (callers filter them).
func foldASCII(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if rep, ok := asciiFold[r]; ok {
			b.WriteString(rep)
			continue
		}
		if r > unicode.MaxASCII {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func atsDedup(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// FoldASCII lowercases s and folds accented letters to ASCII; other
// non-ASCII runes become spaces.
func FoldASCII(s string) string { return foldASCII(s) }
