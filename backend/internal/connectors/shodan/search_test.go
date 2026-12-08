package shodan

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

func TestSearch(t *testing.T) {
	fixture, err := os.ReadFile("testdata/host_search_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	status, body, header := http.StatusOK, string(fixture), ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/shodan/host/search" || q.Get("key") != testKey ||
			q.Get("query") != `http.title:"Danfoss" country:NL` ||
			q.Get("page") != "1" {
			t.Errorf("request %s %s", r.URL.Path, r.URL.RawQuery)
		}
		if header != "" {
			w.Header().Set("Retry-After", header)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := newClient(srv.URL, nil)
	search := func() (domain.SearchPage, error) {
		return c.Search(t.Context(), testKey, `http.title:"Danfoss" country:NL`, "")
	}

	page, err := search()
	if err != nil || page.Total != 4 || len(page.Results) != 4 || page.Schema != Schema || len(page.Samples) != 4 {
		t.Fatalf("page: %+v %v", page, err)
	}
	if page.Next != "" {
		t.Errorf("a short page is the last: next %q", page.Next)
	}
	first := page.Samples[0]
	if first.Indicator != "198.51.100.7" || first.Context != "443/tcp · nginx · Danfoss AK-SM 800 · NL" {
		t.Errorf("first sample %+v", first)
	}
	if s := page.Samples[3]; s.Context != "161/udp · SNMP" {
		t.Errorf("last sample %+v", s)
	}

	status, body = http.StatusBadRequest, `{"error": "Invalid search query"}`
	var rejected domain.QueryRejectedError
	if _, err = search(); !errors.As(err, &rejected) || rejected.Message != "Invalid search query" {
		t.Errorf("bad query: %v", err)
	}
	status, body = http.StatusUnauthorized, `{"error": "Invalid API key"}`
	if _, err = search(); !errors.Is(err, domain.ErrKeyRejected) {
		t.Errorf("bad key: %v", err)
	}
	status, header = http.StatusTooManyRequests, "7"
	var throttled domain.PlatformThrottledError
	if _, err = search(); !errors.As(err, &throttled) || throttled.RetryAfter != 7*time.Second {
		t.Errorf("429: %v", err)
	}
	status, header = http.StatusBadGateway, ""
	if _, err = search(); !errors.Is(err, domain.ErrPlatformUnreachable) || strings.Contains(err.Error(), testKey) {
		t.Errorf("502: %v", err)
	}
}

func TestSearchTimeoutNeverLeaksTheKey(t *testing.T) {
	slow := httptest.NewServer(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }),
	)
	defer slow.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	_, err := newClient(slow.URL, nil).Search(ctx, testKey, "port:22", "")
	if !errors.Is(err, domain.ErrPlatformTimeout) || strings.Contains(err.Error(), testKey) {
		t.Errorf("timeout: %v", err)
	}
	_, err = newClient("http://127.0.0.1:1", nil).Search(t.Context(), testKey, "port:22", "")
	if !errors.Is(err, domain.ErrPlatformUnreachable) || strings.Contains(err.Error(), testKey) {
		t.Errorf("unreachable: %v", err)
	}
}

// Paging: the cursor is the page number; a full page with more Results left has Next, a bad cursor is refused.
func TestSearchPaging(t *testing.T) {
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Query().Get("page"))
		matches := strings.TrimSuffix(strings.Repeat(`{"ip_str":"198.51.100.7","port":443},`, pageSize), ",")
		_, _ = w.Write([]byte(`{"total":250,"matches":[` + matches + `]}`))
	}))
	defer srv.Close()
	c := newClient(srv.URL, nil)

	for cursor, wantNext := range map[string]string{"": "2", "2": "3", "3": ""} {
		page, err := c.Search(t.Context(), testKey, "port:443", cursor)
		if err != nil || page.Next != wantNext {
			t.Errorf("cursor %q: next %q, %v; want next %q", cursor, page.Next, err, wantNext)
		}
	}
	slices.Sort(requested)
	if want := []string{"1", "2", "3"}; !slices.Equal(requested, want) {
		t.Errorf("requested pages %v, want %v", requested, want)
	}
	for _, bad := range []string{"x", "0", "-1"} {
		if _, err := c.Search(t.Context(), testKey, "port:443", bad); err == nil {
			t.Errorf("cursor %q: want an error", bad)
		}
	}
}

// A failure while reading the answer keeps its cause: a timeout or cancel is not "unexpected answer".
func TestSearchAnswerErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("query") {
		case "stall":
			_, _ = w.Write([]byte(`{"total":1,"matches":[`))
			w.(http.Flusher).Flush()
			<-r.Context().Done() // the rest never comes
		case "broken":
			_, _ = w.Write([]byte(`{"total":`))
		case "throttled":
			w.Header().Set("Retry-After", "-5")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	c := newClient(srv.URL+"/", nil) // a trailing slash is trimmed

	short, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Search(short, testKey, "stall", ""); !errors.Is(err, domain.ErrPlatformTimeout) {
		t.Errorf("timeout while reading: %v", err)
	}
	canceled, cancelNow := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancelNow)
	if _, err := c.Search(canceled, testKey, "stall", ""); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel while reading: %v", err)
	}
	_, err := c.Search(t.Context(), testKey, "broken", "")
	if !errors.Is(err, domain.ErrPlatformUnreachable) || !strings.Contains(err.Error(), "unexpected answer") {
		t.Errorf("broken JSON: %v", err)
	}
	var throttled domain.PlatformThrottledError
	if _, err := c.Search(t.Context(), testKey, "throttled", ""); !errors.As(err, &throttled) ||
		throttled.RetryAfter != 0 {
		t.Errorf("a negative Retry-After is no hint: %v", err)
	}
}
