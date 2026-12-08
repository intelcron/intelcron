package urlscan

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

const testKey = "0190a000-test-key-urlscan-000000000001"

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeURLScan answers like urlscan from the fixtures: page 1, page 2 for the first page's search_after, the
// last page for page 2's, and an override (status, body, headers) when set.
type fakeURLScan struct {
	t        *testing.T
	status   int
	body     string
	header   map[string]string
	requests []string
}

func (f *fakeURLScan) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r.URL.RequestURI())
	if r.Header.Get("API-Key") != testKey || strings.Contains(r.URL.RawQuery, testKey) {
		f.t.Errorf("the key goes in the API-Key header only: %s", r.URL.RawQuery)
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
	case r.URL.Path == "/user/quotas/":
		_, _ = w.Write([]byte(fixture(f.t, "quotas.json")))
	case r.URL.Path != "/api/v1/search/" || q.Get("size") != "100":
		f.t.Errorf("request %s", r.URL.RequestURI())
		w.WriteHeader(http.StatusNotFound)
	case q.Get("q") == "page.domain:none.example":
		_, _ = w.Write([]byte(fixture(f.t, "search_empty.json")))
	case q.Get("search_after") == "":
		_, _ = w.Write([]byte(fixture(f.t, "search_page1.json")))
	case q.Get("search_after") == "1796123727780,00000000-0000-7000-8000-000000000003":
		_, _ = w.Write([]byte(fixture(f.t, "search_page2.json")))
	case q.Get("search_after") == "1796121471159,00000000-0000-7000-8000-000000000006":
		_, _ = w.Write([]byte(fixture(f.t, "search_last_page.json")))
	default:
		f.t.Errorf("unexpected search_after %q", q.Get("search_after"))
		w.WriteHeader(http.StatusBadRequest)
	}
}

func TestSearch(t *testing.T) {
	fake := &fakeURLScan{t: t}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	c := newClient(srv.URL, nil)

	page, err := c.Search(t.Context(), testKey, "page.domain:example.com", "")
	if err != nil || page.Total != 10000 || len(page.Results) != 3 || page.Schema != Schema || len(page.Samples) != 3 {
		t.Fatalf("page 1: %+v %v", page, err)
	}
	if page.Next != "1796123727780,00000000-0000-7000-8000-000000000003" {
		t.Errorf("next cursor: %q", page.Next)
	}
	s := page.Samples[0]
	if s.Indicator != "https://example.com/" ||
		s.Context != "192.0.2.10 · Example Domain · from https://phish.example.org/" {
		t.Errorf("redirected sample: %+v", s)
	}
	if s := page.Samples[1]; s.Context != "198.51.100.20 · Example Domain" {
		t.Errorf("plain sample: %+v", s)
	}

	page2, err := c.Search(t.Context(), testKey, "page.domain:example.com", page.Next)
	if err != nil || len(page2.Results) != 3 || page2.Next == "" {
		t.Fatalf("page 2: %+v %v", page2, err)
	}
	last, err := c.Search(t.Context(), testKey, "page.domain:example.com", page2.Next)
	if err != nil || len(last.Results) != 3 || last.Next != "" {
		t.Errorf("last page (has_more false): %+v %v", last, err)
	}
	empty, err := c.Search(t.Context(), testKey, "page.domain:none.example", "")
	if err != nil || empty.Total != 0 || len(empty.Results) != 0 || empty.Next != "" {
		t.Errorf("empty: %+v %v", empty, err)
	}
}

// TestSearchFullPageHasNext: urlscan may answer has_more false on a full page that has a next one; a full page
// still gets a cursor, a shorter one does not.
func TestSearchFullPageHasNext(t *testing.T) {
	var last map[string]any
	if err := json.Unmarshal([]byte(fixture(t, "search_last_page.json")), &last); err != nil {
		t.Fatal(err)
	}
	results, ok := last["results"].([]any)
	if !ok || len(results) == 0 {
		t.Fatalf("fixture without results: %v", last["results"])
	}
	full := make([]any, pageSize)
	for i := range full {
		full[i] = results[i%len(results)]
	}
	last["results"], last["total"], last["has_more"] = full, 218, false
	body, err := json.Marshal(last)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeURLScan{t: t, status: http.StatusOK, body: string(body)}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	page, err := newClient(srv.URL, nil).Search(t.Context(), testKey, "page.title:NCSC", "")
	if err != nil || len(page.Results) != pageSize || page.Next == "" {
		t.Errorf(
			"full page with has_more false: %d Results, next %q, %v; want a next cursor",
			len(page.Results),
			page.Next,
			err,
		)
	}
}

func TestSearchErrors(t *testing.T) {
	fake := &fakeURLScan{t: t}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	search := func() error {
		_, err := newClient(srv.URL, nil).Search(t.Context(), testKey, "page.domain:example.com", "")
		if err != nil && strings.Contains(err.Error(), testKey) {
			t.Errorf("an error holds the key: %v", err)
		}
		return err
	}

	fake.status, fake.body = http.StatusBadRequest, fixture(t, "error_400_key_format.json")
	if err := search(); !errors.Is(err, domain.ErrKeyRejected) {
		t.Errorf("malformed key: %v", err)
	}
	fake.status, fake.body = http.StatusUnauthorized, `{"message":"Unauthorized","status":401}`
	if err := search(); !errors.Is(err, domain.ErrKeyRejected) {
		t.Errorf("unknown key: %v", err)
	}
	fake.status, fake.body = http.StatusBadRequest, `{"message":"Bad Request","status":400,"errors":[`+
		`{"title":"Bad Request","detail":"Invalid query: unknown field 'foo'","status":400}]}`
	var rejected domain.QueryRejectedError
	if err := search(); !errors.As(err, &rejected) || rejected.Message != "Invalid query: unknown field 'foo'" {
		t.Errorf("bad query: %v", err)
	}
	fake.status = http.StatusTooManyRequests
	fake.body = `{"message":"Rate limit exceeded","status":429}`
	fake.header = map[string]string{"X-Rate-Limit-Reset-After": "19"}
	var throttled domain.PlatformThrottledError
	if err := search(); !errors.As(err, &throttled) || throttled.RetryAfter != 19*time.Second {
		t.Errorf("rate limited: %v", err)
	}
	fake.status, fake.body, fake.header = http.StatusBadGateway, "", nil
	if err := search(); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("platform down: %v", err)
	}
	fake.status, fake.body = http.StatusOK, `{"results": [`
	if err := search(); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("broken answer: %v", err)
	}
	_, err := newClient("http://127.0.0.1:1", nil).Search(t.Context(), testKey, "x", "")
	if !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("unreachable: %v", err)
	}
}

func TestCheckKey(t *testing.T) {
	fake := &fakeURLScan{t: t}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	c := newClient(srv.URL, nil)
	check, err := c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid || check.Detail != "Up to 1,000 searches a day, 120 a minute." {
		t.Errorf("valid key: %+v %v", check, err)
	}
	if want := (domain.QuotaUsage{Used: 0, Limit: 1000}); check.Quota == nil || *check.Quota != want {
		t.Errorf("quota: %+v, want the day's searches %+v", check.Quota, want)
	}
	fake.status, fake.body = http.StatusBadRequest, fixture(t, "error_400_key_format.json")
	check, err = c.CheckKey(t.Context(), testKey)
	if err != nil || check.Valid || check.Detail != "urlscan rejected this API key." {
		t.Errorf("malformed key: %+v %v", check, err)
	}
	fake.status = http.StatusTooManyRequests
	if _, err := c.CheckKey(t.Context(), testKey); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("rate limited: %v", err)
	}
}

func TestSearchTimeoutWhileReading(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"total":1,"results":[`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := newClient(srv.URL, nil).Search(ctx, testKey, "x", ""); !errors.Is(err, domain.ErrPlatformTimeout) {
		t.Errorf("timeout while reading: %v", err)
	}
}
