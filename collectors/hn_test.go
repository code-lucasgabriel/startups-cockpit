package collectors

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

func TestNewHN(t *testing.T) {
	if _, err := NewHN(profile.Source{}, nil); err == nil {
		t.Error("nil client should fail")
	}
	c, err := NewHN(profile.Source{Params: map[string]string{"story_id": "123"}}, testClient())
	if err != nil {
		t.Fatal(err)
	}
	if h := c.(*HN); h.Name() != "hn" || h.StoryID != "123" || h.BaseURL != "https://hn.algolia.com" {
		t.Errorf("got %+v", h)
	}
}

func TestHNFetchLatestThread(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{
		"/api/v1/search_by_date?tags=story,author_whoishiring": "hn/search.json",
		"/api/v1/items/42297420":                               "hn/item.json",
	})
	h := &HN{Client: testClient(), BaseURL: srv.URL}
	jobs, err := h.Fetch(context.Background())
	if err != nil {
		t.Fatalf("err=%v requests=%v", err, seen())
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d", len(jobs))
	}
	if h.Unparsed != 1 || !reflect.DeepEqual(h.UnparsedIDs, []string{"42297504"}) {
		t.Errorf("unparsed = %d %v", h.Unparsed, h.UnparsedIDs)
	}

	j := jobs[0]
	boardCheck(t, j, map[string]any{
		"Source": "hn", "ExternalID": "42297501", "Company": "Lambda Robotics", "CompanySlug": "lambda-robotics",
		"Title": "Senior Backend Engineer", "URL": "https://news.ycombinator.com/item?id=42297501",
		"Location": "REMOTE (US only)", "Remote": true, "SalaryText": "$160k-$200k + equity",
		"Description": "Lambda Robotics (YC W21) | Senior Backend Engineer | REMOTE (US only) | $160k-$200k + equity | Full-time\n" +
			"We build fleet software for warehouse robots. Stack: Go, Postgres, Kafka.\n" +
			"Apply: https://lambda.example.com/jobs",
	})
	if !j.PostedAt.Equal(time.Unix(1733155300, 0)) {
		t.Errorf("posted = %v", j.PostedAt)
	}
	if j.Extra["story_id"] != "42297420" || j.Extra["author"] != "lambda_hiring" ||
		j.Extra["header"] != "Lambda Robotics (YC W21) | Senior Backend Engineer | REMOTE (US only) | $160k-$200k + equity | Full-time" {
		t.Errorf("extra = %v", j.Extra)
	}

	boardCheck(t, jobs[1], map[string]any{
		"Company": "Mu Analytics", "Title": "Data Engineer", "Location": "São Paulo, Brazil | ONSITE",
		"Remote": false, "SalaryText": "",
	})

	// A second Fetch resets the unparsed counters.
	if _, err := h.Fetch(context.Background()); err != nil || h.Unparsed != 1 {
		t.Errorf("refetch: err=%v unparsed=%d", err, h.Unparsed)
	}
}

func TestHNFetchFixedStory(t *testing.T) {
	srv, seen := boardServer(t, map[string]string{"/api/v1/items/42297420": "hn/item.json"})
	h := &HN{Client: testClient(), BaseURL: srv.URL, StoryID: "42297420"}
	jobs, err := h.Fetch(context.Background())
	if err != nil || len(jobs) != 2 || len(seen()) != 1 {
		t.Fatalf("jobs=%d err=%v requests=%v", len(jobs), err, seen())
	}
}

func TestHNErrors(t *testing.T) {
	tests := []struct {
		name   string
		routes map[string]string
		body   string
	}{
		{name: "search 404", routes: map[string]string{}},
		{name: "item 404", routes: map[string]string{"/api/v1/search_by_date": "hn/search.json"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := boardServer(t, tt.routes)
			h := &HN{Client: testClient(), BaseURL: srv.URL}
			if _, err := h.Fetch(context.Background()); !IsNotFound(err) {
				t.Errorf("err = %v", err)
			}
		})
	}
	bad := boardStatusServer(t, 200, "{bad")
	if _, err := (&HN{Client: testClient(), BaseURL: bad.URL}).Fetch(context.Background()); err == nil {
		t.Error("bad search json should fail")
	}
	if _, err := (&HN{Client: testClient(), BaseURL: bad.URL, StoryID: "1"}).Fetch(context.Background()); err == nil {
		t.Error("bad item json should fail")
	}
	none := boardStatusServer(t, 200, `{"hits":[{"objectID":"1","title":"Ask HN: Who wants to be hired?"}]}`)
	if _, err := (&HN{Client: testClient(), BaseURL: none.URL}).Fetch(context.Background()); err == nil {
		t.Error("no hiring thread should fail")
	}
}

func TestParseHNHeader(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		company  string
		role     string
		location string
		remote   bool
		ok       bool
	}{
		{
			name: "classic", in: "Acme | Senior Engineer | Remote | Full-time",
			company: "Acme", role: "Senior Engineer", location: "Remote", remote: true, ok: true,
		},
		{
			name: "extra spaces", in: "   Acme   Corp  |   Backend   Dev |  San Francisco, CA   |  ONSITE  ",
			company: "Acme Corp", role: "Backend Dev", location: "San Francisco, CA | ONSITE", ok: true,
		},
		{
			name: "yc batch removed", in: "Lambda (YC W21) | Founding Engineer | NYC | Onsite",
			company: "Lambda", role: "Founding Engineer", location: "NYC | Onsite", ok: true,
		},
		{
			name: "yc batch in brackets", in: "Lambda [YC S19] | SRE | Remote",
			company: "Lambda", role: "SRE", location: "Remote", remote: true, ok: true,
		},
		{
			name: "non-yc parenthetical kept", in: "Omicron (formerly Pi) | Engineer | Remote",
			company: "Omicron (formerly Pi)", role: "Engineer", location: "Remote", remote: true, ok: true,
		},
		{
			name: "missing location", in: "Acme | Staff Engineer",
			company: "Acme", role: "Staff Engineer", ok: true,
		},
		{
			name: "second plain segment is location", in: "Acme | Staff Engineer | Berlin, Germany | https://acme.example.com",
			company: "Acme", role: "Staff Engineer", location: "Berlin, Germany", ok: true,
		},
		{
			name: "remote us only", in: "Acme | Engineer | REMOTE (US only) | $150k-$180k",
			company: "Acme", role: "Engineer", location: "REMOTE (US only)", remote: true, ok: true,
		},
		{
			name: "lowercase", in: "acme | backend engineer | remote (eu timezones) | full time",
			company: "acme", role: "backend engineer", location: "remote (eu timezones)", remote: true, ok: true,
		},
		{
			name: "emojis", in: "🚀 Rocketly 🚀 | 👩‍💻 Frontend Engineer | 🌎 Remote 🌎 | 💰 $120k",
			company: "Rocketly", role: "Frontend Engineer", location: "Remote", remote: true, ok: true,
		},
		{
			name: "hybrid and remote segments", in: "Acme | Engineer | London | Hybrid | Remote (UK)",
			company: "Acme", role: "Engineer", location: "London | Hybrid | Remote (UK)", remote: true, ok: true,
		},
		{
			name: "no remote", in: "Acme | Engineer | Austin, TX | ONSITE, no remote",
			company: "Acme", role: "Engineer", location: "Austin, TX | ONSITE, no remote", ok: true,
		},
		{
			name: "role missing, only location", in: "Acme | Remote | Full-time",
			company: "Acme", location: "Remote", remote: true, ok: true,
		},
		{
			name: "visa and urls ignored", in: "Acme | Visa sponsorship | www.acme.io | ML Engineer | acme.com/jobs | REMOTE",
			company: "Acme", role: "ML Engineer", location: "REMOTE", remote: true, ok: true,
		},
		{
			name: "salary in euros", in: "Acme | Engineer | €70k–€90k | Remote",
			company: "Acme", role: "Engineer", location: "Remote", remote: true, ok: true,
		},
		{
			name: "only first line counts", in: "Acme | Engineer | Remote\nSecond line | with | pipes",
			company: "Acme", role: "Engineer", location: "Remote", remote: true, ok: true,
		},
		{
			name: "leading blank lines", in: "\n\n  Acme | Engineer\nbody",
			company: "Acme", role: "Engineer", ok: true,
		},
		{name: "no pipe", in: "We are hiring engineers in Berlin.", ok: false},
		{name: "pipe on second line only", in: "We are hiring\nAcme | Engineer", ok: false},
		{name: "empty company", in: " | Engineer | Remote", ok: false},
		{name: "emoji-only company", in: "🚀 | Engineer", ok: false},
		{name: "empty", in: "", ok: false},
		{
			name: "company too long", ok: false,
			in: "We are a small team building the next generation of developer tooling for teams who care about reliability and speed | Engineer",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, r, l, rem, ok := ParseHNHeader(tt.in)
			if c != tt.company || r != tt.role || l != tt.location || rem != tt.remote || ok != tt.ok {
				t.Errorf("got (%q, %q, %q, %v, %v), want (%q, %q, %q, %v, %v)",
					c, r, l, rem, ok, tt.company, tt.role, tt.location, tt.remote, tt.ok)
			}
		})
	}
}

// Headers from the December 2026 thread. The order of the segments varies,
// and the parser used to take the first plain segment as the role, so a
// city ended up as the title and the role as the location.
func TestParseHNHeaderClassifiesSegments(t *testing.T) {
	tests := []struct {
		in       string
		company  string
		role     string
		location string
		remote   bool
	}{
		{
			in:      "Qualcomm | Canada | Full Time | Engineer | Remote(Canada)| QEMU",
			company: "Qualcomm", role: "Engineer", location: "Canada | Remote(Canada)", remote: true,
		},
		{
			in:      "Enthought | Tokyo, Japan | Senior Infrastructure Engineer | Salary: ¥10M to ¥14M per year | Full-time | HYBRID | https://careers.enthought.com/jobs/senior-infrastructure-eng...",
			company: "Enthought", role: "Senior Infrastructure Engineer", location: "Tokyo, Japan | HYBRID",
		},
		{
			in:      "Uncountable | NY, SF, London (UK) & Toronto (CA) (In-Person) | Full-Stack Engineering",
			company: "Uncountable", role: "Full-Stack Engineering", location: "NY, SF, London (UK) & Toronto (CA) (In-Person)",
		},
		{
			in:      "Prior Labs | Berlin / Freiburg / NYC | ONSITE | Full-time | Multiple Roles | Prior Labs",
			company: "Prior Labs", role: "Multiple Roles", location: "Berlin / Freiburg / NYC | ONSITE",
		},
		{
			in:      "Shepherd (Series B) | ONSITE | San Francisco, CA & New York City, NY",
			company: "Shepherd (Series B)", location: "ONSITE | San Francisco, CA & New York City, NY",
		},
		{
			in:      "Eagle | NYC | ONSITE | Full-time | $200K-$300K + equity",
			company: "Eagle", location: "NYC | ONSITE",
		},
		{
			in:      "SwingVision | Berkeley, CA | Full time + Internships",
			company: "SwingVision", location: "Berkeley, CA",
		},
		{
			in:      "Middesk | Full-time | NYC / SF | Hybrid | https://www.middesk.com/",
			company: "Middesk", location: "NYC / SF | Hybrid",
		},
		{
			in:      "FUTO | https://futo.tech/ | Austin, TX | REMOTE(Worldwide) or ONSITE | Full Time",
			company: "FUTO", location: "Austin, TX | REMOTE(Worldwide) or ONSITE", remote: true,
		},
		{
			in:      "Beacon AI | 3 days hybrid in San Carlos, CA | Apply: https://beaconai.co/careers",
			company: "Beacon AI", location: "3 days hybrid in San Carlos, CA",
		},
		{
			in:      "Small company | Seattle, LA | REMOTE (US) | $100-120k; will consider half-time",
			company: "Small company", location: "Seattle, LA | REMOTE (US)", remote: true,
		},
		{
			in:      "Namespace | San Francisco, CA / New York, NY / Zurich, Switzerland / Germany / United Kingdom | Full-time | REMOTE or HYBRID (Switzerland) | https://namespace.so",
			company: "Namespace", location: "San Francisco, CA / New York, NY / Zurich, Switzerland / Germany / United Kingdom | REMOTE or HYBRID (Switzerland)", remote: true,
		},
		{
			in:      "Lyra | Full-Time | Applied AI Engineer | Hybrid Remote/SF (US Citizenship Required) | Building the AI that builds satellites.",
			company: "Lyra", role: "Applied AI Engineer", location: "Hybrid Remote/SF (US Citizenship Required)", remote: true,
		},
		{
			in:      "InterviewSparrow | Staff Software Engineer (MERN + LangChain) | REMOTE (India) | Full-time | ₹45-65 LPA",
			company: "InterviewSparrow", role: "Staff Software Engineer (MERN + LangChain)", location: "REMOTE (India)", remote: true,
		},
		{
			in:      "Mary & Pip | Full-Stack Software Engineer | REMOTE US | Nodejs, React Native, AWS, Postgres SQL, Plaid, Alpaca, Clerk integrations",
			company: "Mary & Pip", role: "Full-Stack Software Engineer", location: "REMOTE US", remote: true,
		},
		{
			in:      "ML6 | Senior AI Engineer | Python, TensorFlow, PyTorch, GCP, AWS, Azure | Full-time | Amsterdam, Berlin, Munich, Eindhoven, Ghent (EU) On-site/hybrid",
			company: "ML6", role: "Senior AI Engineer", location: "Amsterdam, Berlin, Munich, Eindhoven, Ghent (EU) On-site/hybrid",
		},
		{
			in:      "Tasig | Founding engineer, as an owner | REMOTE (US; East Coast time preferred) | Starting when our first funding closes, likely 2027",
			company: "Tasig", role: "Founding engineer, as an owner", location: "REMOTE (US; East Coast time preferred)", remote: true,
		},
		{
			in:      "Distru (https://www.distru.com) | AI Product Engineer | AI Product Manager | VP of Product (AI focus) | REMOTE (Americas & Europe) | Full-Time",
			company: "Distru (https://www.distru.com)", role: "AI Product Engineer", location: "REMOTE (Americas & Europe)", remote: true,
		},
		{
			in:      "Sustaind | LegalTech | Bielefeld | Remote",
			company: "Sustaind", role: "LegalTech", location: "Bielefeld | Remote", remote: true,
		},
		{
			in:      "ClearWatt | Product Engineer | London, UK | ONSITE (in person, not remote) | Full-time | £40k–£60k",
			company: "ClearWatt", role: "Product Engineer", location: "London, UK | ONSITE (in person, not remote)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.company, func(t *testing.T) {
			c, r, l, rem, ok := ParseHNHeader(tt.in)
			if !ok || c != tt.company || r != tt.role || l != tt.location || rem != tt.remote {
				t.Errorf("got (%q, %q, %q, %v, %v)\nwant (%q, %q, %q, %v, true)",
					c, r, l, rem, ok, tt.company, tt.role, tt.location, tt.remote)
			}
		})
	}
}

func TestHNSalary(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Acme | Eng | Remote | $150k-$180k + equity", "$150k-$180k + equity"},
		{"Acme | Eng | Remote | 120-150k USD | 0.5% equity", "120-150k USD"},
		{"Acme | Eng | R$ 15.000/mês | Remote", "R$ 15.000/mês"},
		{"Acme | Eng | €80k | Remote, $100/hr", "€80k | Remote, $100/hr"},
		{"Acme | Eng | Remote | https://acme.example.com/usd", ""},
		{"$100k Corp | Eng | Remote", ""},
		{"Acme | Eng | Remote", ""},
		{"InterviewSparrow | Staff Engineer | REMOTE (India) | Full-time | ₹45-65 LPA", "₹45-65 LPA"},
		{"Enthought | Tokyo, Japan | Engineer | ¥10M to ¥14M per year", "¥10M to ¥14M per year"},
	}
	for _, tt := range tests {
		if got := hnSalary(tt.in); got != tt.want {
			t.Errorf("hnSalary(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHNText(t *testing.T) {
	in := "Acme | Eng<p>Para one &amp; more.<P>Para <i>two</i>."
	if got := hnText(in); got != "Acme | Eng\nPara one & more.\nPara two." {
		t.Errorf("hnText = %q", got)
	}
}
