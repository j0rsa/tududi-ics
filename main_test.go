package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testSecret = "0123456789abcdef0123456789abcdef"

func TestSealOpen(t *testing.T) {
	s, err := NewSealer(testSecret)
	if err != nil {
		t.Fatal(err)
	}
	key := "tt_" + strings.Repeat("a", 64)
	tok, err := s.Seal(key)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tok, key) || strings.ContainsAny(tok, "+/=") {
		t.Fatalf("token leaks key or is not URL-safe: %s", tok)
	}
	got, err := s.Open(tok)
	if err != nil || got != key {
		t.Fatalf("Open = %q, %v", got, err)
	}
	tok2, _ := s.Seal(key)
	if tok2 == tok {
		t.Fatal("tokens must use random nonces")
	}

	// tampering, wrong key, garbage
	b := []byte(tok)
	b[len(b)/2] ^= 1
	if _, err := s.Open(string(b)); err == nil {
		t.Fatal("tampered token accepted")
	}
	other, _ := NewSealer(strings.Repeat("z", 32))
	if _, err := other.Open(tok); err == nil {
		t.Fatal("token opened with another key")
	}
	for _, bad := range []string{"", "abc", "!!!", strings.Repeat("A", 10)} {
		if _, err := s.Open(bad); err == nil {
			t.Fatalf("garbage %q accepted", bad)
		}
	}
	if _, err := NewSealer("short"); err == nil {
		t.Fatal("short secret accepted")
	}
}

func TestFoldingAndEscaping(t *testing.T) {
	var buf bytes.Buffer
	long := strings.Repeat("Привет, мир; ", 20) + "line\nbreak"
	ev := Event{UID: "u@x", Summary: long, AllDay: true, Start: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC), End: time.Date(2025, 1, 3, 0, 0, 0, 0, time.UTC), Stamp: time.Unix(0, 0)}
	if err := WriteICS(&buf, "cal", []Event{ev}, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, l := range strings.Split(strings.TrimSuffix(out, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("line longer than 75 octets: %d %q", len(l), l)
		}
		if !utf8Valid(l) {
			t.Fatalf("folding split a UTF-8 sequence: %q", l)
		}
	}
	unfolded := strings.ReplaceAll(out, "\r\n ", "")
	if !strings.Contains(unfolded, `SUMMARY:Привет\, мир\; `) || !strings.Contains(unfolded, `line\nbreak`) {
		t.Fatalf("escaping wrong:\n%s", unfolded)
	}
	if !strings.Contains(out, "DTSTART;VALUE=DATE:20250102\r\n") || !strings.Contains(out, "X-PUBLISHED-TTL:PT5M") {
		t.Fatalf("missing fields:\n%s", out)
	}
}

func utf8Valid(s string) bool { return strings.ToValidUTF8(s, "\uFFFD") == s }

func ptr[T any](v T) *T { return &v }

func TestBuildEvents(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Madrid")
	now := time.Date(2026, 11, 24, 10, 0, 0, 0, loc)
	url := func(uid string) string { return "https://td/task/" + uid }
	tasks := []Task{
		{UID: "allday", Name: "Buy milk", DueDate: ptr("2026-11-26")},
		{UID: "timed", Name: "[Call](https://x.test/a) Bob", DueDate: ptr("2026-11-25"), DueHasTime: true, DueTime: ptr("09:30"), EstimatedMinutes: ptr(45),
			Project: &struct {
				Name string `json:"name"`
			}{"Home"}, Tags: []Tag{{"work"}}},
		{UID: "overdue", Name: "Old", DueDate: ptr("2026-11-01")},
		{UID: "far", Name: "Far", DueDate: ptr("2027-06-01")},
		{UID: "done", Name: "Done", DueDate: ptr("2026-11-26"), Status: StatusDone},
		{UID: "cancelled", Name: "C", DueDate: ptr("2026-11-26"), Status: StatusCancelled},
		{UID: "nodue", Name: "No due"},
		{UID: "edge", Name: "Last day", DueDate: ptr("2026-12-22")}, // today + 4 weeks
	}
	evs := BuildEvents(tasks, loc, now, FeedOptions{Weeks: 4, Overdue: "today"}, 30, url)
	got := map[string]Event{}
	for _, e := range evs {
		got[strings.TrimSuffix(e.UID, "@tududi-ics")] = e
	}
	for _, want := range []string{"allday", "timed", "overdue", "edge"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}
	for _, not := range []string{"far", "done", "cancelled", "nodue"} {
		if _, ok := got[not]; ok {
			t.Errorf("unexpected %s", not)
		}
	}
	tm := got["timed"]
	if tm.AllDay || !tm.Start.Equal(time.Date(2026, 11, 25, 9, 30, 0, 0, loc)) || tm.End.Sub(tm.Start) != 45*time.Minute {
		t.Errorf("timed event wrong: %+v", tm)
	}
	if tm.Summary != "Call Bob" || !strings.Contains(tm.Description, "https://x.test/a") || !strings.Contains(tm.Description, "Project: Home") {
		t.Errorf("summary/description wrong: %q / %q", tm.Summary, tm.Description)
	}
	od := got["overdue"]
	if !od.AllDay || od.Start.Format("2006-01-02") != "2026-11-24" || !strings.HasPrefix(od.Summary, "⚠") {
		t.Errorf("overdue wrong: %+v", od)
	}
	ad := got["allday"]
	if !ad.AllDay || ad.Start.Format("20060102") != "20261126" || ad.End.Format("20060102") != "20261127" {
		t.Errorf("all-day wrong: %+v", ad)
	}

	hidden := BuildEvents(tasks, loc, now, FeedOptions{Weeks: 4, Overdue: "hide"}, 30, url)
	for _, e := range hidden {
		if strings.HasPrefix(e.UID, "overdue") {
			t.Error("overdue not hidden")
		}
	}
}

func TestStatusUnmarshal(t *testing.T) {
	for in, want := range map[string]Status{`2`: StatusDone, `"done"`: StatusDone, `"cancelled"`: StatusCancelled, `null`: StatusNotStarted, `"3"`: StatusArchived} {
		var s Status
		if err := json.Unmarshal([]byte(in), &s); err != nil || s != want {
			t.Errorf("%s → %v, %v", in, s, err)
		}
	}
}

// End-to-end against a fake tududi.
func TestServer(t *testing.T) {
	const key = "tt_valid"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/profile":
			io.WriteString(w, `{"email":"me@example.com","timezone":"Europe/Madrid"}`)
		case "/api/v1/tasks":
			if r.URL.Query().Get("offset") == "0" {
				io.WriteString(w, `{"tasks":[{"uid":"a1","name":"Pay rent","status":0,"due_date":"2026-11-30","due_has_time":false}],"pagination":{"hasMore":true}}`)
			} else {
				io.WriteString(w, `{"tasks":[{"uid":"b2","name":"Dentist","status":"in_progress","due_date":"2026-11-25","due_has_time":true,"due_time":"16:00"}],"pagination":{"hasMore":false}}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	cfg := Config{BasePath: "/feed", TududiURL: fake.URL, TududiPublicURL: "https://todo.example.com", EncryptionKey: testSecret,
		DefaultWeeks: 4, MaxWeeks: 52, DefaultTZ: "UTC", EventMinutes: 30, CacheTTL: 5 * time.Minute, RequestTimeout: 5 * time.Second}
	sealer, _ := NewSealer(cfg.EncryptionKey)
	srv, err := NewServer(cfg, sealer, NewTududi(fake.URL, fake.Client()), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	srv.now = func() time.Time { return time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC) }
	h := srv.Handler()

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := do("GET", "/feed/", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "/feed/static/app.js") {
		t.Fatalf("index: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("GET", "/feed/static/app.js", ""); rec.Code != 200 {
		t.Fatalf("static: %d", rec.Code)
	}
	if rec := do("GET", "/healthz", ""); rec.Code != 200 {
		t.Fatalf("healthz: %d", rec.Code)
	}
	if rec := do("POST", "/feed/api/link", `{"apiKey":"tt_wrong"}`); rec.Code != 401 {
		t.Fatalf("bad key: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do("POST", "/feed/api/link", `{"apiKey":"nope"}`); rec.Code != 400 {
		t.Fatalf("malformed key: %d", rec.Code)
	}
	rec := do("POST", "/feed/api/link", `{"apiKey":"tt_valid"}`)
	var lr linkResponse
	json.Unmarshal(rec.Body.Bytes(), &lr)
	if rec.Code != 200 || lr.Token == "" || lr.Email != "me@example.com" {
		t.Fatalf("link: %d %s", rec.Code, rec.Body.String())
	}

	rec = do("GET", "/feed/cal/"+lr.Token+".ics?weeks=2&name=My+Tasks", "")
	out := rec.Body.String()
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/calendar; charset=utf-8" {
		t.Fatalf("feed: %d %s", rec.Code, out)
	}
	for _, want := range []string{
		"X-WR-CALNAME:My Tasks",
		"UID:a1@tududi-ics", "DTSTART;VALUE=DATE:20261130", "SUMMARY:Pay rent",
		"UID:b2@tududi-ics", "DTSTART:20261125T150000Z", "DTEND:20261125T153000Z", // 16:00 Madrid = 15:00Z
		"URL:https://todo.example.com/task/b2",
	} {
		if !strings.Contains(out, want+"\r\n") {
			t.Errorf("feed missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, key) {
		t.Fatal("feed leaks API key")
	}

	if rec := do("GET", "/feed/cal/garbage.ics", ""); rec.Code != 404 {
		t.Fatalf("garbage token: %d", rec.Code)
	}
	revoked, _ := sealer.Seal("tt_revoked")
	if rec := do("GET", "/feed/cal/"+revoked+".ics", ""); rec.Code != 403 {
		t.Fatalf("revoked key: %d", rec.Code)
	}
}
