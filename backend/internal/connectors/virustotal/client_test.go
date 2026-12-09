package virustotal

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
	"github.com/intelcron/intelcron/internal/platform/logging"
)

const (
	testKey    = "0000000000000000000000000000000000000000000000000000000000test01"
	ipCursor   = "eJyrVkrOzytJzSvJLy0BABRiBCs="
	ipQuery    = "entity:ip p:5+"
	urlQuery   = "entity:url p:5+ fs:2d"
	emptyQuery = "entity:file tag:example"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeVirusTotal answers like VirusTotal from the fixtures: the IP search's first page, then (with its cursor) a
// last page; the URL search; an empty search; the quotas; and an override (status, body, headers) when set.
type fakeVirusTotal struct {
	t        *testing.T
	status   int
	body     string
	header   map[string]string
	requests []string
}

func (f *fakeVirusTotal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.URL.RequestURI())
	if r.Header.Get("x-apikey") != testKey || strings.Contains(r.URL.RawQuery, testKey) {
		f.t.Errorf("the key goes in the x-apikey header, never the query string: %s", r.URL.RawQuery)
	}
	for k, v := range f.header {
		w.Header().Set(k, v)
	}
	if f.status != 0 {
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.body))
		return
	}
	q := r.URL.Query()
	switch {
	case r.URL.Path == "/users/"+testKey+"/overall_quotas":
		_, _ = w.Write([]byte(fixture(f.t, "quotas.json")))
	case r.URL.Path != "/intelligence/search" || q.Get("limit") != "100" || q.Has("descriptors_only"):
		f.t.Errorf("request %s", r.URL.RequestURI())
		w.WriteHeader(http.StatusNotFound)
	case q.Get("query") == ipQuery && q.Get("cursor") == "":
		_, _ = w.Write([]byte(fixture(f.t, "search_ips_page1.json")))
	case q.Get("query") == ipQuery && q.Get("cursor") == ipCursor:
		_, _ = w.Write([]byte(fixture(f.t, "search_files.json")))
	case q.Get("query") == urlQuery:
		_, _ = w.Write([]byte(fixture(f.t, "search_urls.json")))
	case q.Get("query") == emptyQuery:
		_, _ = w.Write([]byte(fixture(f.t, "search_empty.json")))
	default:
		f.t.Errorf("unexpected search %s", r.URL.RawQuery)
		w.WriteHeader(http.StatusBadRequest)
	}
}

func serve(t *testing.T, f *fakeVirusTotal) Client {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return newClient(srv.URL, nil)
}

func TestSearch(t *testing.T) {
	c := serve(t, &fakeVirusTotal{})

	page, err := c.Search(t.Context(), testKey, ipQuery, "")
	if err != nil || page.Total != 3247939 || len(page.Results) != 3 || page.Schema != Schema || page.Next != ipCursor {
		t.Fatalf("page 1: total %d, %d Results, next %q, %v", page.Total, len(page.Results), page.Next, err)
	}
	if s := page.Samples[0]; s.Indicator != "192.0.2.10" ||
		s.Context != "AS64496 Example Hosting 1 · RO · 10 malicious" {
		t.Errorf("IP sample: %+v", s)
	}
	last, err := c.Search(t.Context(), testKey, ipQuery, page.Next)
	if err != nil || len(last.Results) != 1 || last.Next != "" {
		t.Fatalf("last page: %d Results, next %q, %v", len(last.Results), last.Next, err)
	}
	if s := last.Samples[0]; !strings.HasPrefix(s.Indicator, "5da3b5ae") ||
		s.Context != "Win32 EXE · sample.exe · 52 malicious" {
		t.Errorf("file sample: %+v", s)
	}

	urls, err := c.Search(t.Context(), testKey, urlQuery, "")
	if err != nil || len(urls.Samples) != 3 {
		t.Fatalf("URLs: %+v %v", urls, err)
	}
	if s := urls.Samples[0]; s.Indicator != "https://login.example.org/" ||
		s.Context != "Example Domain · to https://www.example.com/landing · 9 malicious" {
		t.Errorf("redirected URL sample: %+v", s)
	}
	if s := urls.Samples[1]; s.Context != "Example Domain · 5 malicious" {
		t.Errorf("plain URL sample: %+v", s)
	}

	empty, err := c.Search(t.Context(), testKey, emptyQuery, "")
	if err != nil || empty.Total != 0 || len(empty.Results) != 0 || empty.Next != "" {
		t.Errorf("empty: %+v %v", empty, err)
	}
}

func TestSearchRepeatedCursor(t *testing.T) {
	c := serve(t, &fakeVirusTotal{status: http.StatusOK, body: fixture(t, "search_ips_page1.json")})
	if _, err := c.Search(t.Context(), testKey, ipQuery, ipCursor); !errors.Is(err, ErrRepeatedCursor) {
		t.Errorf("same cursor back: %v", err)
	}
}

func TestSearchErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		header map[string]string
		check  func(error) bool
	}{
		{"invalid query", http.StatusBadRequest, fixture(t, "error_400.json"), nil, func(err error) bool {
			var r domain.QueryRejectedError
			return errors.As(err, &r) && r.Message == "Invalid prefix: domain:"
		}},
		{"wrong key", http.StatusUnauthorized, fixture(t, "error_401.json"), nil, func(err error) bool {
			return errors.Is(err, domain.ErrKeyRejected)
		}},
		{"no premium access", http.StatusForbidden,
			`{"error":{"code":"ForbiddenError","message":"You are not allowed to perform the requested operation"}}`,
			nil, func(err error) bool { return errors.Is(err, domain.ErrKeyRejected) }},
		{"quota used up", http.StatusTooManyRequests, fixture(t, "error_429.json"), nil, func(err error) bool {
			return errors.Is(err, domain.ErrQuotaExhausted)
		}},
		{"too many requests", http.StatusTooManyRequests,
			`{"error":{"code":"TooManyRequestsError","message":"slow down"}}`,
			map[string]string{"Retry-After": "7"}, func(err error) bool {
				var th domain.PlatformThrottledError
				return errors.As(err, &th) && th.RetryAfter == 7*time.Second
			}},
		{"transient", http.StatusServiceUnavailable, `{"error":{"code":"TransientError","message":"retry"}}`, nil,
			func(err error) bool { return errors.Is(err, domain.ErrPlatformUnreachable) }},
		{"not JSON", http.StatusOK, `<html>`, nil, func(err error) bool {
			return errors.Is(err, domain.ErrPlatformUnreachable)
		}},
		{"error in a 200", http.StatusOK, fixture(t, "error_400.json"), nil, func(err error) bool {
			var r domain.QueryRejectedError
			return errors.As(err, &r)
		}},
	} {
		c := serve(t, &fakeVirusTotal{status: tc.status, body: tc.body, header: tc.header})
		_, err := c.Search(t.Context(), testKey, "p:5+", "")
		if !tc.check(err) {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err != nil && strings.Contains(err.Error(), testKey) {
			t.Errorf("%s: the error holds the key", tc.name)
		}
	}
}

func TestCheckKey(t *testing.T) {
	c := serve(t, &fakeVirusTotal{})
	check, err := c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid {
		t.Fatalf("check: %+v %v", check, err)
	}
	// The group's daily limit has less left (30,000 − 13,216) than the user's (20,000 − 154).
	if check.Quota == nil || *check.Quota != (domain.QuotaUsage{Used: 13216, Limit: 30000}) {
		t.Errorf("quota: %+v", check.Quota)
	}
	if check.Detail != "Up to 20,000 (30,000 for the group) API requests a day; a search page uses 1." {
		t.Errorf("detail: %q", check.Detail)
	}

	rejected := serve(t, &fakeVirusTotal{status: http.StatusUnauthorized, body: fixture(t, "error_401.json")})
	if check, err := rejected.CheckKey(t.Context(), testKey); err != nil || check.Valid {
		t.Errorf("wrong key: %+v %v", check, err)
	}
	down := serve(t, &fakeVirusTotal{status: http.StatusBadGateway})
	if _, err := down.CheckKey(t.Context(), testKey); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("platform down: %v", err)
	}
}

func TestCheckKeyIntelligenceOnly(t *testing.T) {
	body := `{"data":{"api_requests_daily":{"user":{"allowed":0,"used":0}},
		"intelligence_searches_monthly":{"user":{"allowed":0,"used":0},"group":{"allowed":5000,"used":1200}}}}`
	c := serve(t, &fakeVirusTotal{status: http.StatusOK, body: body})
	check, err := c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid || check.Quota != nil ||
		!strings.Contains(check.Detail, "Intelligence searches (1,200 of 5,000 used this month)") {
		t.Errorf("intelligence-only key: %+v %v", check, err)
	}
}

// TestCheckKeyLogsNoKey: the key check's path holds the key; the debug line shows a placeholder.
func TestCheckKeyLogsNoKey(t *testing.T) {
	f := &fakeVirusTotal{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()
	var buf bytes.Buffer
	c := newClient(srv.URL, logging.New(&buf, slog.LevelDebug, "json"))
	if _, err := c.CheckKey(t.Context(), testKey); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), testKey) || !strings.Contains(buf.String(), "/users/{key}/overall_quotas") {
		t.Errorf("log: %s", &buf)
	}
}
