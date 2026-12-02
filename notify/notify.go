// Package notify delivers the daily digest: Telegram bot, e-mail over SMTP
// or plain stdout. A channel that is not configured is never used.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/code-lucasgabriel/startups-cockpit/profile"
)

// Message is one notification. Text is required; HTML is optional and used
// by channels that can show it (e-mail).
type Message struct {
	Subject string
	Text    string
	HTML    string
}

// Notifier delivers a message on one channel.
type Notifier interface {
	Name() string
	Send(ctx context.Context, m Message) error
}

// ErrNotConfigured is returned by Send on a channel missing its settings.
var ErrNotConfigured = errors.New("notify: channel not configured")

// TelegramBaseURL is the public Bot API.
const TelegramBaseURL = "https://api.telegram.org"

// telegramMaxText is the Bot API limit for one message (4096 UTF-16 units);
// we stay under it counting runes.
const telegramMaxText = 4000

// Telegram sends messages through a Telegram bot.
type Telegram struct {
	Token   string
	ChatID  string
	BaseURL string       // defaults to TelegramBaseURL
	HTTP    *http.Client // defaults to a client with a 30s timeout
}

// Name implements Notifier.
func (t *Telegram) Name() string { return "telegram" }

// Configured reports whether token and chat id are set.
func (t *Telegram) Configured() bool {
	return t != nil && strings.TrimSpace(t.Token) != "" && strings.TrimSpace(t.ChatID) != ""
}

// Send implements Notifier. Long texts are split into several messages.
func (t *Telegram) Send(ctx context.Context, m Message) error {
	if !t.Configured() {
		return ErrNotConfigured
	}
	text := m.Text
	if m.Subject != "" {
		text = m.Subject + "\n\n" + text
	}
	for _, part := range splitText(text, telegramMaxText) {
		if err := t.sendOne(ctx, part); err != nil {
			return err
		}
	}
	return nil
}

func (t *Telegram) sendOne(ctx context.Context, text string) error {
	base := strings.TrimRight(t.BaseURL, "/")
	if base == "" {
		base = TelegramBaseURL
	}
	body, err := json.Marshal(map[string]any{
		"chat_id":                  t.ChatID,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+t.Token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	hc := t.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		// The URL holds the token: never echo it.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("telegram: send: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode < 200 || resp.StatusCode > 299 || !out.OK {
		msg := out.Description
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return fmt.Errorf("telegram: status %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// splitText cuts s into chunks of at most max runes, preferring line
// breaks.
func splitText(s string, max int) []string {
	var out []string
	for utf8.RuneCountInString(s) > max {
		cut := runeOffset(s, max)
		// A newline right at the cut is a perfect break point too.
		if i := strings.LastIndex(s[:cut+1], "\n"); i > 0 {
			cut = i
		}
		out = append(out, strings.TrimRight(s[:cut], "\n"))
		s = strings.TrimLeft(s[cut:], "\n")
	}
	if s != "" || len(out) == 0 {
		out = append(out, s)
	}
	return out
}

// runeOffset returns the byte offset of the n-th rune of s.
func runeOffset(s string, n int) int {
	i := 0
	for off := range s {
		if i == n {
			return off
		}
		i++
	}
	return len(s)
}

// SendMailFunc has the signature of net/smtp.SendMail.
type SendMailFunc func(addr string, a smtp.Auth, from string, to []string, msg []byte) error

// Email sends messages over SMTP with net/smtp.
type Email struct {
	Host string
	Port string // defaults to 587
	User string // empty means no authentication
	Pass string
	From string
	To   []string

	SendMail SendMailFunc // defaults to smtp.SendMail; tests replace it
	Now      func() time.Time
}

// Name implements Notifier.
func (e *Email) Name() string { return "email" }

// Configured reports whether host, sender and at least one recipient are
// set.
func (e *Email) Configured() bool {
	return e != nil && strings.TrimSpace(e.Host) != "" && strings.TrimSpace(e.From) != "" && len(e.To) > 0
}

// Send implements Notifier. The message is multipart/alternative with the
// text and, when present, the HTML version.
func (e *Email) Send(_ context.Context, m Message) error {
	if !e.Configured() {
		return ErrNotConfigured
	}
	port := e.Port
	if port == "" {
		port = "587"
	}
	var auth smtp.Auth
	if e.User != "" {
		auth = smtp.PlainAuth("", e.User, e.Pass, e.Host)
	}
	msg, err := e.build(m)
	if err != nil {
		return err
	}
	send := e.SendMail
	if send == nil {
		send = smtp.SendMail
	}
	if err := send(net.JoinHostPort(e.Host, port), auth, e.From, e.To, msg); err != nil {
		return fmt.Errorf("email: %w", err)
	}
	return nil
}

func (e *Email) build(m Message) ([]byte, error) {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	hdr := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	hdr("From", e.From)
	hdr("To", strings.Join(e.To, ", "))
	hdr("Subject", mimeHeader(m.Subject))
	hdr("Date", now().Format(time.RFC1123Z))
	hdr("MIME-Version", "1.0")
	hdr("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	b.WriteString("\r\n")
	parts := []struct{ ctype, body string }{{"text/plain; charset=utf-8", m.Text}}
	if m.HTML != "" {
		parts = append(parts, struct{ ctype, body string }{"text/html; charset=utf-8", m.HTML})
	}
	for _, p := range parts {
		w, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.ctype},
			"Content-Transfer-Encoding": {"8bit"},
		})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, strings.ReplaceAll(p.body, "\n", "\r\n")); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// mimeHeader encodes a header value as RFC 2047 when it is not plain ASCII.
func mimeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?utf-8?q?" + qEncode(s) + "?="
		}
	}
	return s
}

func qEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c == ' ':
			b.WriteByte('_')
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "=%02X", c)
		}
	}
	return b.String()
}

// Stdout writes messages to a writer. It is always configured.
type Stdout struct {
	W io.Writer
}

// Name implements Notifier.
func (s *Stdout) Name() string { return "stdout" }

// Send implements Notifier.
func (s *Stdout) Send(_ context.Context, m Message) error {
	if s == nil || s.W == nil {
		return ErrNotConfigured
	}
	if m.Subject != "" {
		if _, err := fmt.Fprintf(s.W, "%s\n\n", m.Subject); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(s.W, strings.TrimRight(m.Text, "\n"))
	return err
}

// Multi sends to every notifier and joins their errors. One failing
// channel does not stop the others.
type Multi []Notifier

// Name implements Notifier.
func (m Multi) Name() string {
	names := make([]string, len(m))
	for i, n := range m {
		names[i] = n.Name()
	}
	return strings.Join(names, "+")
}

// Send implements Notifier.
func (m Multi) Send(ctx context.Context, msg Message) error {
	var errs []error
	for _, n := range m {
		if err := n.Send(ctx, msg); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n.Name(), err))
		}
	}
	return errors.Join(errs...)
}

// Environment variables read by FromConfig for SMTP.
const (
	EnvSMTPHost = "COCKPIT_SMTP_HOST"
	EnvSMTPPort = "COCKPIT_SMTP_PORT"
	EnvSMTPUser = "COCKPIT_SMTP_USER"
	EnvSMTPPass = "COCKPIT_SMTP_PASS"
	EnvSMTPFrom = "COCKPIT_SMTP_FROM"
)

// FromConfig returns the channels that are fully configured: Telegram when
// notify.telegram has token and chat_id; e-mail when notify.email is set
// and the COCKPIT_SMTP_* variables give at least host and sender. getenv
// is usually os.Getenv. The result is empty when nothing is configured.
func FromConfig(cfg profile.Config, getenv func(string) string) Multi {
	var out Multi
	tg := &Telegram{Token: cfg.Notify.Telegram.Token, ChatID: cfg.Notify.Telegram.ChatID}
	if tg.Configured() {
		out = append(out, tg)
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	var to []string
	for r := range strings.SplitSeq(cfg.Notify.Email, ",") {
		if r = strings.TrimSpace(r); r != "" {
			to = append(to, r)
		}
	}
	em := &Email{
		Host: getenv(EnvSMTPHost),
		Port: getenv(EnvSMTPPort),
		User: getenv(EnvSMTPUser),
		Pass: getenv(EnvSMTPPass),
		From: getenv(EnvSMTPFrom),
		To:   to,
	}
	if em.Configured() {
		out = append(out, em)
	}
	return out
}
