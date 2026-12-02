package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllowedHosts(t *testing.T) {
	e := newEnv(t)
	h, err := New(Deps{Store: e.st, Profile: e.prof, Config: e.cfg, Tracks: e.trk,
		Now: func() time.Time { return testNow }, AllowedHosts: []string{"localhost", "127.0.0.1", "::1"}})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		host string
		want int
	}{
		{"127.0.0.1:8080", http.StatusOK},
		{"localhost:8080", http.StatusOK},
		{"LOCALHOST", http.StatusOK},
		{"[::1]:8080", http.StatusOK},
		{"evil.example:8080", http.StatusMisdirectedRequest},
		{"127.0.0.1.evil.example", http.StatusMisdirectedRequest},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = c.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("Host %q = %d, want %d", c.host, rec.Code, c.want)
		}
	}
}

func TestNoAllowedHostsAcceptsAny(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "my-lan-box:8080"
	if rec := e.do(req); rec.Code != http.StatusOK {
		t.Errorf("code = %d", rec.Code)
	}
}
