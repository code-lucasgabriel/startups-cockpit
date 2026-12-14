package practice

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/code-lucasgabriel/startups-cockpit/collectors"
)

func client() *collectors.Client {
	c := collectors.NewClient("test")
	c.MinGap, c.MaxRetries = 0, 0
	return c
}

func TestCodeforces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("handle") == "ghost" || r.URL.Query().Get("handles") == "ghost" {
			http.Error(w, `{"status":"FAILED"}`, http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/api/user.status":
			io.WriteString(w, `{"status":"OK","result":[
{"verdict":"OK","problem":{"contestId":1,"index":"A","rating":800}},
{"verdict":"OK","problem":{"contestId":1,"index":"A","rating":800}},
{"verdict":"WRONG_ANSWER","problem":{"contestId":1,"index":"B","rating":1500}},
{"verdict":"OK","problem":{"contestId":2,"index":"C","rating":1500}},
{"verdict":"OK","problem":{"contestId":3,"index":"D","rating":2100}},
{"verdict":"OK","problem":{"contestId":4,"index":"E"}}]}`)
		case "/api/user.info":
			io.WriteString(w, `{"status":"OK","result":[{"maxRating":1650}]}`)
		}
	}))
	defer srv.Close()
	b := Bases{Codeforces: srv.URL}
	res, err := Sync(context.Background(), client(), b, Account{Platform: Codeforces, Handle: "me"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1A easy (1) + 2C medium (2) + 3D hard (3) + 4E unrated medium (2).
	if res.Solved != 4 || res.Points != 8 || res.Rating != 1650 {
		t.Errorf("res = %+v", res)
	}
	_, err = Sync(context.Background(), client(), b, Account{Platform: Codeforces, Handle: "ghost"}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "não encontrado") {
		t.Errorf("unknown handle err = %v", err)
	}
}

func TestCSES(t *testing.T) {
	var gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie = r.Header.Get("Cookie")
		if gotCookie != "PHPSESSID=good" {
			io.WriteString(w, `<a class="account" href="/login">Login</a>`)
			return
		}
		io.WriteString(w, `<a class="account" href="/user/7">me</a>
<li class="task"><span class="task-score icon full"></span></li>
<li class="task"><span class="task-score icon full"></span></li>
<li class="task"><span class="task-score icon zero"></span></li>
<li class="task"><span class="task-score icon "></span></li>`)
	}))
	defer srv.Close()
	b := Bases{CSES: srv.URL}
	res, err := Sync(context.Background(), client(), b, Account{Platform: CSES, Secret: "good"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Solved != 2 || res.Points != 4 {
		t.Errorf("res = %+v", res)
	}
	_, err = Sync(context.Background(), client(), b, Account{Platform: CSES, Secret: "PHPSESSID=old"}, nil, nil)
	if !errors.Is(err, ErrExpired) {
		t.Errorf("expired cookie err = %v", err)
	}
	if strings.Contains(err.Error(), "old") {
		t.Errorf("error leaks the cookie: %v", err)
	}
}

func TestLeetCodePublic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Variables["u"] == "ghost" {
			io.WriteString(w, `{"data":{"matchedUser":null,"recentAcSubmissionList":[]}}`)
			return
		}
		io.WriteString(w, `{"data":{"matchedUser":{"submitStatsGlobal":{"acSubmissionNum":[
{"difficulty":"All","count":6},{"difficulty":"Easy","count":3},{"difficulty":"Medium","count":2},{"difficulty":"Hard","count":1}]}},
"recentAcSubmissionList":[
{"titleSlug":"two-sum","timestamp":"1764000000"},
{"titleSlug":"two-sum","timestamp":"1764000100"},
{"titleSlug":"not-in-list","timestamp":"1764000000"}]}}`)
	}))
	defer srv.Close()
	b := Bases{LeetCode: srv.URL}
	want := map[string]bool{"two-sum": true}
	res, err := Sync(context.Background(), client(), b, Account{Platform: LeetCode, Handle: "me"}, want, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Solved != 6 || res.Points != 3+4+3 {
		t.Errorf("res = %+v", res)
	}
	// Two accepts the same day are one session; unwanted slugs are left out.
	if len(res.Accepted) != 1 || len(res.Accepted["two-sum"]) != 1 || !res.Accepted["two-sum"][0].Equal(time.Unix(1764000000, 0)) {
		t.Errorf("accepted = %v", res.Accepted)
	}
	if _, err := Sync(context.Background(), client(), b, Account{Platform: LeetCode, Handle: "ghost"}, want, nil); err == nil {
		t.Error("unknown user: no error")
	}
}

func TestLeetCodeWithCookie(t *testing.T) {
	var asked []string // slugs whose history was read
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie := r.Header.Get("Cookie")
		if r.URL.Path == "/api/problems/all/" {
			if !strings.Contains(cookie, "LEETCODE_SESSION=s1") {
				io.WriteString(w, `{"user_name":"","stat_status_pairs":[]}`)
				return
			}
			io.WriteString(w, `{"user_name":"me","stat_status_pairs":[
{"stat":{"question__title_slug":"two-sum"},"status":"ac","difficulty":{"level":1}},
{"stat":{"question__title_slug":"3sum"},"status":"ac","difficulty":{"level":2}},
{"stat":{"question__title_slug":"lru-cache"},"status":"notac","difficulty":{"level":2}},
{"stat":{"question__title_slug":"other"},"status":"ac","difficulty":{"level":3}},
{"stat":{"question__title_slug":"never"},"status":null,"difficulty":{"level":1}}]}`)
			return
		}
		if r.Header.Get("X-CSRFToken") != "tok" {
			http.Error(w, "csrf", http.StatusForbidden)
			return
		}
		var req gqlRequest
		json.NewDecoder(r.Body).Decode(&req)
		if slug, ok := req.Variables["slug"].(string); ok {
			asked = append(asked, slug)
		}
		switch {
		case req.Variables["u"] == "me":
			io.WriteString(w, `{"data":{"recentAcSubmissionList":[
{"titleSlug":"3sum","timestamp":"1765000000"},
{"titleSlug":"other","timestamp":"1765000000"}]}}`)
		case req.Variables["slug"] == "two-sum" && req.Variables["offset"] == float64(0):
			io.WriteString(w, `{"data":{"questionSubmissionList":{"hasNext":true,"submissions":[{"timestamp":"1764000000","statusDisplay":"Accepted"}]}}}`)
		case req.Variables["slug"] == "two-sum":
			io.WriteString(w, `{"data":{"questionSubmissionList":{"hasNext":false,"submissions":[{"timestamp":"1760000000","statusDisplay":"Accepted"}]}}}`)
		default:
			io.WriteString(w, `{"data":{"questionSubmissionList":{"hasNext":false,"submissions":[{"timestamp":"1762000000","statusDisplay":"Accepted"}]}}}`)
		}
	}))
	defer srv.Close()
	b := Bases{LeetCode: srv.URL}
	want := map[string]bool{"two-sum": true, "3sum": true, "lru-cache": true}
	acct := Account{Platform: LeetCode, Secret: "Cookie: csrftoken=tok; LEETCODE_SESSION=s1"}
	res, err := Sync(context.Background(), client(), b, acct, want, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Solved != 3 || res.Points != 1+2+3 || res.Handle != "me" {
		t.Errorf("res = %+v", res)
	}
	if got := res.Accepted["two-sum"]; len(got) != 2 || !got[0].Equal(time.Unix(1760000000, 0)) {
		t.Errorf("two-sum = %v (both pages, oldest first)", got)
	}
	// 3sum: its history plus the recent accept; unwanted slugs are left out.
	if len(res.Accepted["3sum"]) != 2 || res.Accepted["lru-cache"] != nil || res.Accepted["other"] != nil {
		t.Errorf("accepted = %v", res.Accepted)
	}

	// A known slug's history is not read again: its new accepts come from
	// the recent list.
	asked = nil
	known := map[string]bool{"two-sum": true, "3sum": true}
	res, err = Sync(context.Background(), client(), b, acct, want, known)
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 0 {
		t.Errorf("history read for known slugs %v", asked)
	}
	if got := res.Accepted["3sum"]; len(got) != 1 || !got[0].Equal(time.Unix(1765000000, 0)) || res.Accepted["two-sum"] != nil {
		t.Errorf("accepted = %v", res.Accepted)
	}

	_, err = Sync(context.Background(), client(), b, Account{Platform: LeetCode, Secret: "expired-value"}, want, nil)
	if !errors.Is(err, ErrExpired) || strings.Contains(err.Error(), "expired-value") {
		t.Errorf("expired err = %v", err)
	}
}

func TestBreadth(t *testing.T) {
	synced := time.Unix(1, 0)
	if _, ok := Breadth([]Account{{Platform: LeetCode, Handle: "x"}}); ok {
		t.Error("never-synced accounts give a breadth")
	}
	for _, c := range []struct {
		name string
		acc  []Account
		want float64
	}{
		{"volume adds across platforms", []Account{{SyncedAt: synced, Points: 200}, {SyncedAt: synced, Points: 100}}, 0.5},
		{"volume caps at 1", []Account{{SyncedAt: synced, Points: 2000}}, 1},
		{"rating wins when higher", []Account{{SyncedAt: synced, Points: 60, Rating: 1800}}, 0.8},
		{"low rating is zero, volume stays", []Account{{SyncedAt: synced, Points: 120, Rating: 900}}, 0.2},
	} {
		got, ok := Breadth(c.acc)
		if !ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: breadth = %v, %v; want %v", c.name, got, ok, c.want)
		}
	}
	if got := Blend(1, 0); math.Abs(got-0.6) > 1e-9 {
		t.Errorf("Blend(1,0) = %v", got)
	}
}

func TestCookieHeader(t *testing.T) {
	for in, want := range map[string]string{
		"abc":                       "LEETCODE_SESSION=abc",
		" Cookie: a=1; csrftoken=x": "a=1; csrftoken=x",
		"LEETCODE_SESSION=abc":      "LEETCODE_SESSION=abc",
	} {
		if got := cookieHeader(in, "LEETCODE_SESSION"); got != want {
			t.Errorf("cookieHeader(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cookieValue("a=1; csrftoken=x", "csrftoken"); got != "x" {
		t.Errorf("cookieValue = %q", got)
	}
}
