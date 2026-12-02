package normalize

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/code-lucasgabriel/startups-cockpit/model"
)

// Derived tags the scorer relies on.
const (
	TagEarlyStage = "early-stage"
	TagWeb3       = "web3"
	TagOpenSource = "open-source"
	TagHQBrazil   = "hq:BR"
	tagTZPrefix   = "tz:"
)

var (
	reEarlyStage = regexp.MustCompile(`(?i)\b(pre[- ]seed|seed[- ](stage|round|funded|funding|backed)|series[- ]a\b|early[- ]stage)|\(YC [WSFX]\d{2}\)|\bYC [WSFX]\d{2}\b|\bY Combinator\b`)
	reWeb3       = regexp.MustCompile(`(?i)\b(blockchains?|web3|web 3\.0|crypto|cryptocurrenc(y|ies)|smart contracts?|ethereum|solana|defi|on-chain|onchain)\b`)
	reOpenSource = regexp.MustCompile(`(?i)\b(open[- ]source|oss)\b`)

	// Company tags that imply a derived tag.
	earlyStageCompanyTags = map[string]bool{"yc": true, "seed": true, "pre-seed": true, "series-a": true, "early-stage": true}
	brazilSources         = map[string]bool{"gupy": true}

	// Timezone overlap: a sentence that talks about hours or overlap and
	// names a timezone.
	reTZContext = regexp.MustCompile(`(?i)\b(overlap\w*|hours|time ?zones?|availab\w*|aligned|align|core|working|business hours|schedule|based in|within)\b`)
	reTZName    = regexp.MustCompile(`\b(PST|PDT|PT|EST|EDT|ET|CST|CDT|MST|MDT|CET|CEST|BST|GMT|UTC|BRT|(?:Pacific|Eastern|Central|Mountain)(?: Standard| Daylight)? [Tt]ime|(?:Pacific|Eastern|Central|Mountain|London) (?:[Tt]ime|hours|business hours|working hours|timezone|time zone))\b(\s*[+\-−]\s*\d{1,2}(?::?\d{2})?)?`)
	tzOffsets   = map[string]int{
		"PST": -8, "PDT": -8, "PT": -8, "Pacific": -8,
		"MST": -7, "MDT": -7, "Mountain": -7,
		"CST": -6, "CDT": -6, "Central": -6,
		"EST": -5, "EDT": -5, "ET": -5, "Eastern": -5,
		"GMT": 0, "UTC": 0, "London": 0, "BST": 0,
		"CET": 1, "CEST": 1,
		"BRT": -3,
	}
	reSentenceSplit = regexp.MustCompile(`[.!?\n]+\s*`)
)

// Tags returns the job's tags: the company tags, the raw tags and tags
// derived from the text (title, company name and description):
//
//   - "early-stage": seed, pre-seed, series A, early-stage, a YC batch like
//     "(YC W24)", or a company tag yc/seed/series-a.
//   - "web3": blockchain, web3, crypto, smart contract, ethereum, solana.
//   - "open-source": open source, open-source, OSS.
//   - "hq:BR": company tag hq:BR, a Brazilian source (gupy), or
//     Extra["hq"]/Extra["country"] set to BR.
//   - "tz:<offset>": the description asks for overlap with a timezone, e.g.
//     "tz:-8" for PST, "tz:+1" for CET, "tz:0" for GMT/UTC.
//
// The result is sorted and deduplicated.
func Tags(raw model.RawJob, company *model.Company, description string) []string {
	set := map[string]bool{}
	add := func(t string) {
		if t = strings.TrimSpace(t); t != "" {
			set[t] = true
		}
	}
	text := raw.Title + "\n" + raw.Company + "\n" + description
	source := raw.Source
	if company != nil {
		for _, t := range company.Tags {
			add(t)
			if earlyStageCompanyTags[strings.ToLower(t)] {
				add(TagEarlyStage)
			}
			if strings.EqualFold(t, TagHQBrazil) {
				add(TagHQBrazil)
			}
		}
		text += "\n" + company.Name
		if company.Source != "" && brazilSources[company.Source] {
			add(TagHQBrazil)
		}
	}
	for _, t := range raw.Tags {
		add(t)
		if earlyStageCompanyTags[strings.ToLower(t)] {
			add(TagEarlyStage)
		}
	}
	if reEarlyStage.MatchString(text) {
		add(TagEarlyStage)
	}
	if reWeb3.MatchString(text) {
		add(TagWeb3)
	}
	if reOpenSource.MatchString(text) {
		add(TagOpenSource)
	}
	if brazilSources[source] || isBR(raw.Extra["hq"]) || isBR(raw.Extra["country"]) {
		add(TagHQBrazil)
	}
	for _, tz := range timezoneTags(description) {
		add(tz)
	}
	out := make([]string, 0, len(set))
	for t := range set {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func isBR(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "br", "bra", "brazil", "brasil":
		return true
	}
	return false
}

// timezoneTags returns "tz:<offset>" for each timezone named in a sentence
// that asks for overlap or working hours.
func timezoneTags(description string) []string {
	var out []string
	for _, sent := range reSentenceSplit.Split(description, -1) {
		if !reTZContext.MatchString(sent) {
			continue
		}
		for _, idx := range reTZName.FindAllStringSubmatchIndex(sent, -1) {
			m := []string{sent[idx[0]:idx[1]], sent[idx[2]:idx[3]], ""}
			if idx[4] >= 0 {
				m[2] = sent[idx[4]:idx[5]]
			}
			// "PT-BR" is a language, not Pacific Time.
			if m[1] == "PT" && m[2] == "" && strings.HasPrefix(sent[idx[1]:], "-") {
				continue
			}
			off := tzOffsets[strings.Fields(m[1])[0]]
			if m[2] != "" {
				// "UTC-3", "GMT+1": the written offset wins.
				d := strings.NewReplacer(" ", "", "−", "-").Replace(m[2])
				if k := strings.IndexByte(d, ':'); k >= 0 {
					d = d[:k]
				} else if len(d) > 3 {
					d = d[:len(d)-2] // "+0530" style
				}
				n, err := strconv.Atoi(d)
				if err != nil {
					continue
				}
				off += n
			}
			out = append(out, formatTZ(off))
		}
	}
	return out
}

func formatTZ(off int) string {
	if off > 0 {
		return tagTZPrefix + "+" + strconv.Itoa(off)
	}
	return tagTZPrefix + strconv.Itoa(off)
}
