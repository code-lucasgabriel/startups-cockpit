// Package cv reads a CV and suggests profile fields from it: skills with a
// starting level, seniority, job families and links. It uses the same rules
// and dictionaries as the job normalizer, so a skill is named the same way in
// the CV and in the jobs. Everything here is a suggestion the person confirms;
// the structured profile stays the source of the score.
package cv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"

	"github.com/code-lucasgabriel/startups-cockpit/dictionaries"
	"github.com/code-lucasgabriel/startups-cockpit/model"
	"github.com/code-lucasgabriel/startups-cockpit/normalize"
)

// MaxBytes caps an uploaded CV.
const MaxBytes = 10 << 20

// ErrUnsupported is returned for file types other than PDF and plain text.
var ErrUnsupported = errors.New("cv: formato não suportado (use PDF, .txt ou .md)")

// ErrNoText is returned when a file has no extractable text, e.g. a scanned
// PDF that is only images.
var ErrNoText = errors.New("cv: nenhum texto encontrado no arquivo (PDF escaneado?) — cole o texto do CV")

// ExtractText returns the plain text of a CV file, chosen by its extension.
func ExtractText(name string, data []byte) (string, error) {
	if len(data) > MaxBytes {
		return "", fmt.Errorf("cv: arquivo maior que %d MB", MaxBytes>>20)
	}
	var text string
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		t, err := pdfText(data)
		if err != nil {
			return "", err
		}
		text = t
	case ".txt", ".md", ".markdown", "":
		if !utf8.Valid(data) {
			return "", fmt.Errorf("cv: o arquivo de texto não está em UTF-8")
		}
		text = string(data)
	default:
		return "", ErrUnsupported
	}
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if text == "" {
		return "", ErrNoText
	}
	return text, nil
}

func pdfText(data []byte) (text string, err error) {
	// The PDF reader panics on some malformed files; turn that into an error.
	defer func() {
		if r := recover(); r != nil {
			text, err = "", fmt.Errorf("cv: PDF inválido: %v", r)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("cv: PDF inválido: %w", err)
	}
	var b strings.Builder
	for i := 1; i <= r.NumPage(); i++ {
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		rows, err := p.GetTextByRow()
		if err != nil {
			continue
		}
		for _, row := range rows {
			var line []string
			for _, w := range row.Content {
				line = append(line, w.S)
			}
			b.WriteString(strings.Join(line, " "))
			b.WriteByte('\n')
		}
	}
	if b.Len() == 0 {
		// Fall back to the whole-document text stream.
		rd, err := r.GetPlainText()
		if err != nil {
			return "", fmt.Errorf("cv: PDF sem texto: %w", err)
		}
		all, err := io.ReadAll(rd)
		if err != nil {
			return "", err
		}
		return string(all), nil
	}
	return b.String(), nil
}

// SkillSuggestion is one skill found in the CV.
type SkillSuggestion struct {
	Name     string // canonical, as in the dictionaries
	Mentions int    // lines that mention it
	Level    int    // suggested level 0-3
}

// Suggestion is what the CV suggests for the profile.
type Suggestion struct {
	Name      string
	Skills    []SkillSuggestion
	Years     float64         // total years of experience, 0 if unknown
	Seniority model.Seniority // suggested current level
	Families  []string        // job families named in the CV's titles
	Links     map[string]string
}

var (
	reYearsExplicit = regexp.MustCompile(`(?i)\b(\d{1,2})\+?\s*(?:years|yrs|anos)\b`)
	reYearRange     = regexp.MustCompile(`(?i)\b((?:19|20)\d{2})\s*(?:[-–—]|to|até|a)\s*((?:19|20)\d{2}|present|current|now|atual|presente|hoje|o momento)\b`)
	reLinkedIn      = regexp.MustCompile(`(?i)(?:https?://)?(?:[a-z]{2,3}\.)?linkedin\.com/in/[A-Za-z0-9_%-]+/?`)
	reGitHub        = regexp.MustCompile(`(?i)(?:https?://)?github\.com/[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})`)
	reNameLine      = regexp.MustCompile(`^[\p{L}][\p{L}'.-]*(?:\s+[\p{L}][\p{L}'.-]*){1,4}$`)
)

// Analyze reads text and suggests profile fields. now anchors "present" in
// date ranges. A nil d uses the embedded dictionaries.
func Analyze(text string, d *dictionaries.Dicts, now time.Time) Suggestion {
	if d == nil {
		d = dictionaries.MustLoad()
	}
	s := Suggestion{Links: map[string]string{}}
	lines := strings.Split(text, "\n")

	// Skills: count the lines that mention each one, using the job rules
	// (word boundaries, synonyms, the "go" verb rule).
	mentions := map[string]int{}
	for _, l := range lines {
		req, nice := normalize.ExtractSkills(l, d)
		for _, sk := range append(req, nice...) {
			mentions[sk]++
		}
	}
	for name, n := range mentions {
		s.Skills = append(s.Skills, SkillSuggestion{Name: name, Mentions: n, Level: levelFor(n)})
	}
	sort.Slice(s.Skills, func(i, j int) bool {
		if s.Skills[i].Mentions != s.Skills[j].Mentions {
			return s.Skills[i].Mentions > s.Skills[j].Mentions
		}
		return s.Skills[i].Name < s.Skills[j].Name
	})

	s.Years = years(text, now)
	s.Seniority = seniority(lines, s.Years)
	s.Families = families(lines, d)
	s.Name = name(lines)
	if m := reLinkedIn.FindString(text); m != "" {
		s.Links["linkedin"] = withScheme(m)
	}
	if m := reGitHub.FindString(text); m != "" {
		s.Links["github"] = withScheme(m)
	}
	return s
}

// levelFor turns how often a skill shows up into a starting level: a skill
// named across several roles or projects is likely one the person works
// with. The person adjusts it; it is only a starting point.
func levelFor(mentions int) int {
	switch {
	case mentions >= 3:
		return 2
	case mentions >= 1:
		return 1
	}
	return 0
}

// years prefers an explicit "N years" (the largest under 50) and otherwise
// measures from the earliest start year of a date range to the latest end.
func years(text string, now time.Time) float64 {
	best := 0
	for _, m := range reYearsExplicit.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil && n < 50 {
			best = max(best, n)
		}
	}
	if best > 0 {
		return float64(best)
	}
	first, last := 0, 0
	for _, m := range reYearRange.FindAllStringSubmatch(text, -1) {
		start, _ := strconv.Atoi(m[1])
		end := now.Year()
		if n, err := strconv.Atoi(m[2]); err == nil {
			end = n
		}
		if start > now.Year() || end < start {
			continue
		}
		if first == 0 || start < first {
			first = start
		}
		last = max(last, end)
	}
	if first == 0 {
		return 0
	}
	return float64(last - first)
}

// seniority takes the level from the CV's headline (its first lines) when it
// names one, else maps years of experience.
func seniority(lines []string, yrs float64) model.Seniority {
	for i, l := range lines {
		if i >= 8 {
			break
		}
		if s := normalize.Seniority(l); s != "" {
			return s
		}
	}
	switch {
	case yrs <= 0:
		return ""
	case yrs < 1:
		return model.SeniorityIntern
	case yrs < 3:
		return model.SeniorityJunior
	case yrs < 5:
		return model.SeniorityMid
	case yrs < 9:
		return model.SenioritySenior
	default:
		return model.SeniorityStaff
	}
}

// families collects the job families of short lines (role titles).
func families(lines []string, d *dictionaries.Dicts) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range lines {
		if len(l) > 80 {
			continue
		}
		if f := normalize.FamilyWith(d, l); f != "" && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// name guesses the person's name: the first short line made only of words.
func name(lines []string) string {
	for i, l := range lines {
		if i >= 5 {
			break
		}
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if reNameLine.MatchString(l) && normalize.Seniority(l) == "" && normalize.Family(l) == "" {
			return l
		}
	}
	return ""
}

func withScheme(u string) string {
	u = strings.TrimRight(u, "/")
	if !strings.HasPrefix(strings.ToLower(u), "http") {
		u = "https://" + u
	}
	return u
}
