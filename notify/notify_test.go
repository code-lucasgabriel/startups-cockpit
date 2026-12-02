package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/smtp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

type tgCall struct {
	Path   string
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
}

func telegramServer(t *testing.T, status int, reply string) (*httptest.Server, *[]tgCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []tgCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %q", ct)
		}
		var c tgCall
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Errorf("decode: %v", err)
		}
		c.Path = r.URL.Path
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestTelegramSend(t *testing.T) {
	srv, calls := telegramServer(t, 200, `{"ok":true}`)
	tg := &Telegram{Token: "123:abc", ChatID: "42", BaseURL: srv.URL}
	if err := tg.Send(context.Background(), Message{Subject: "Resumo", Text: "3 vagas novas"}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %d", len(*calls))
	}
	c := (*calls)[0]
	if c.Path != "/bot123:abc/sendMessage" || c.ChatID != "42" || c.Text != "Resumo\n\n3 vagas novas" {
		t.Errorf("call = %+v", c)
	}
}

func TestTelegramSplitsLongText(t *testing.T) {
	srv, calls := telegramServer(t, 200, `{"ok":true}`)
	line := strings.Repeat("é", 99) + "\n"
	text := strings.Repeat(line, 100) // 10000 runes
	tg := &Telegram{Token: "t", ChatID: "1", BaseURL: srv.URL}
	if err := tg.Send(context.Background(), Message{Text: text}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(*calls))
	}
	total := 0
	for _, c := range *calls {
		n := utf8.RuneCountInString(c.Text)
		if n > telegramMaxText {
			t.Errorf("part has %d runes", n)
		}
		if !utf8.ValidString(c.Text) {
			t.Error("part is not valid UTF-8")
		}
		total += strings.Count(c.Text, "é")
	}
	if total != 9900 {
		t.Errorf("total é = %d, want 9900", total)
	}
}

func TestTelegramErrors(t *testing.T) {
	srv, _ := telegramServer(t, 400, `{"ok":false,"description":"Bad Request: chat not found"}`)
	tg := &Telegram{Token: "secret-token", ChatID: "1", BaseURL: srv.URL}
	err := tg.Send(context.Background(), Message{Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Errorf("err = %v", err)
	}

	srv2, _ := telegramServer(t, 200, `{"ok":false,"description":"nope"}`)
	tg.BaseURL = srv2.URL
	if err := tg.Send(context.Background(), Message{Text: "x"}); err == nil {
		t.Error("ok=false should be an error")
	}

	// A network error must not leak the token, which is part of the URL.
	tg.BaseURL = "http://127.0.0.1:1"
	err = tg.Send(context.Background(), Message{Text: "x"})
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Errorf("err = %v", err)
	}
}

func TestNotConfiguredNeverSends(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	for _, tg := range []*Telegram{{BaseURL: srv.URL}, {Token: "t", BaseURL: srv.URL}, {ChatID: "1", BaseURL: srv.URL}} {
		if err := tg.Send(context.Background(), Message{Text: "x"}); !errors.Is(err, ErrNotConfigured) {
			t.Errorf("err = %v", err)
		}
	}
	if hit {
		t.Error("unconfigured telegram made a request")
	}
	sent := false
	em := &Email{Host: "smtp.example", From: "a@example.com", SendMail: func(string, smtp.Auth, string, []string, []byte) error {
		sent = true
		return nil
	}}
	if err := em.Send(context.Background(), Message{Text: "x"}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("email err = %v", err)
	}
	if sent {
		t.Error("unconfigured email was sent")
	}
	if err := (&Stdout{}).Send(context.Background(), Message{Text: "x"}); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("stdout err = %v", err)
	}
}

func TestEmailSend(t *testing.T) {
	var gotAddr, gotFrom string
	var gotTo []string
	var gotMsg []byte
	var gotAuth smtp.Auth
	em := &Email{
		Host: "smtp.example", User: "u", Pass: "p", From: "cockpit@example.com",
		To:  []string{"me@example.com"},
		Now: func() time.Time { return time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC) },
		SendMail: func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
			gotAddr, gotAuth, gotFrom, gotTo, gotMsg = addr, a, from, to, msg
			return nil
		},
	}
	err := em.Send(context.Background(), Message{Subject: "Resumo diário", Text: "linha 1\nlinha 2", HTML: "<p>oi</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if gotAddr != "smtp.example:587" || gotFrom != "cockpit@example.com" || len(gotTo) != 1 || gotAuth == nil {
		t.Errorf("addr=%q from=%q to=%v auth=%v", gotAddr, gotFrom, gotTo, gotAuth)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(gotMsg))
	if err != nil {
		t.Fatal(err)
	}
	subj, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subj != "Resumo diário" {
		t.Errorf("subject = %q (%v)", subj, err)
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("content-type = %q (%v)", mt, err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	var types, bodies []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		types = append(types, p.Header.Get("Content-Type"))
		bodies = append(bodies, string(b))
	}
	if len(types) != 2 || !strings.HasPrefix(types[0], "text/plain") || !strings.HasPrefix(types[1], "text/html") {
		t.Fatalf("parts = %v", types)
	}
	if bodies[0] != "linha 1\r\nlinha 2" || bodies[1] != "<p>oi</p>" {
		t.Errorf("bodies = %q", bodies)
	}

	em.SendMail = func(string, smtp.Auth, string, []string, []byte) error { return errors.New("boom") }
	if err := em.Send(context.Background(), Message{Text: "x"}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestEmailNoAuthWithoutUser(t *testing.T) {
	var gotAuth smtp.Auth = smtp.PlainAuth("", "x", "y", "z")
	em := &Email{Host: "h", Port: "25", From: "f@x", To: []string{"t@x"},
		SendMail: func(addr string, a smtp.Auth, _ string, _ []string, _ []byte) error {
			if addr != "h:25" {
				t.Errorf("addr = %q", addr)
			}
			gotAuth = a
			return nil
		}}
	if err := em.Send(context.Background(), Message{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if gotAuth != nil {
		t.Error("auth should be nil without a user")
	}
}

func TestStdoutAndMulti(t *testing.T) {
	var buf bytes.Buffer
	failing := &Telegram{} // not configured
	m := Multi{failing, &Stdout{W: &buf}}
	err := m.Send(context.Background(), Message{Subject: "S", Text: "corpo\n"})
	if !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v", err)
	}
	if buf.String() != "S\n\ncorpo\n" {
		t.Errorf("stdout = %q", buf.String())
	}
	if m.Name() != "telegram+stdout" {
		t.Errorf("name = %q", m.Name())
	}
}

func TestFromConfig(t *testing.T) {
	cfg := profile.DefaultConfig()
	if got := FromConfig(cfg, nil); len(got) != 0 {
		t.Errorf("empty config gave %v", got.Name())
	}
	cfg.Notify.Telegram.Token = "t"
	if got := FromConfig(cfg, nil); len(got) != 0 {
		t.Error("telegram without chat id should not be configured")
	}
	cfg.Notify.Telegram.ChatID = "1"
	cfg.Notify.Email = "me@example.com, other@example.com"
	env := map[string]string{EnvSMTPHost: "smtp.example", EnvSMTPFrom: "c@example.com", EnvSMTPPort: "2525"}
	got := FromConfig(cfg, func(k string) string { return env[k] })
	if got.Name() != "telegram+email" {
		t.Fatalf("got %q", got.Name())
	}
	em := got[1].(*Email)
	if em.Port != "2525" || len(em.To) != 2 || em.To[1] != "other@example.com" {
		t.Errorf("email = %+v", em)
	}
	delete(env, EnvSMTPHost)
	if got := FromConfig(cfg, func(k string) string { return env[k] }); got.Name() != "telegram" {
		t.Errorf("without SMTP host got %q", got.Name())
	}
}

func TestSplitText(t *testing.T) {
	if got := splitText("", 10); len(got) != 1 || got[0] != "" {
		t.Errorf("empty = %q", got)
	}
	got := splitText("aaaa\nbbbb\ncccc", 9)
	if len(got) != 2 || got[0] != "aaaa\nbbbb" || got[1] != "cccc" {
		t.Errorf("got %q", got)
	}
	got = splitText(strings.Repeat("x", 25), 10)
	if len(got) != 3 || got[2] != "xxxxx" {
		t.Errorf("no newline: %q", got)
	}
}
