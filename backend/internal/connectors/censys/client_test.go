package censys

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/intelcron/intelcron/internal/collection/domain"
)

const testKey = "censys-test-token-1234"

// fixture reads a file from testdata.
func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeCensys answers like Censys from the fixtures: search page 1 without a page token, the last page for page 1's
// token, the credits, and an override (status, body, headers) when set. It records what each search asked for.
type fakeCensys struct {
	t        *testing.T
	status   int
	body     string
	header   map[string]string
	searches []map[string]any
	orgIDs   []string
}

func (f *fakeCensys) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+testKey || strings.Contains(r.URL.RawQuery, testKey) {
		f.t.Errorf("the token goes in the Authorization header only: %q %s", r.Header.Get("Authorization"), r.URL)
	}
	f.orgIDs = append(f.orgIDs, r.URL.Query().Get("organization_id"))
	for k, v := range f.header {
		w.Header().Set(k, v)
	}
	if f.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		if f.status == http.StatusUnprocessableEntity {
			w.Header().Set("Content-Type", "application/problem+json")
		}
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.body))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v3/accounts/users/credits":
		_, _ = w.Write([]byte(fixture(f.t, "user_credits.json")))
	case r.Method == http.MethodGet && r.URL.Path == "/v3/accounts/organizations/org-1/credits":
		_, _ = w.Write([]byte(fixture(f.t, "organization_credits.json")))
	case r.Method == http.MethodPost && r.URL.Path == "/v3/global/search/query":
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			f.t.Errorf("search body: %v", err)
		}
		f.searches = append(f.searches, body)
		switch {
		case body["query"] == "nothing":
			_, _ = w.Write([]byte(fixture(f.t, "search_empty.json")))
		case body["page_token"] == nil:
			_, _ = w.Write([]byte(fixture(f.t, "search_page1.json")))
		case body["page_token"] == "synthetic-page-token-2":
			_, _ = w.Write([]byte(fixture(f.t, "search_last_page.json")))
		default:
			f.t.Errorf("unexpected page_token %v", body["page_token"])
			w.WriteHeader(http.StatusBadRequest)
		}
	default:
		f.t.Errorf("request %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
}

func newFake(t *testing.T) (*fakeCensys, Client) {
	t.Helper()
	fake := &fakeCensys{t: t}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return fake, newClient(srv.URL, "", nil)
}

func TestSearch(t *testing.T) {
	fake, c := newFake(t)
	page, err := c.Search(t.Context(), testKey, "host.services.port: 102", "")
	if err != nil || page.Total != 5 || len(page.Results) != 3 || page.Schema != Schema ||
		page.Next != "synthetic-page-token-2" {
		t.Fatalf("page 1: %+v %v", page, err)
	}
	if got := fake.searches[0]; got["query"] != "host.services.port: 102" || got["page_size"] != float64(pageSize) {
		t.Errorf("search body: %v", got)
	}
	// Results are stored as Censys sent them: each hit's own JSON.
	var hit map[string]json.RawMessage
	if err := json.Unmarshal(page.Results[0], &hit); err != nil || hit["host_v1"] == nil {
		t.Errorf("first Result is the raw host hit: %s", page.Results[0])
	}
	wantSamples := []domain.ResultSample{
		{Indicator: "192.0.2.10", Context: "102/tcp S7 · EXAMPLE-NET"},
		{Indicator: "Portal.Example.com:8443", Context: "web property"},
		{
			Indicator: "0000000000000000000000000000000000000000000000000000000000000001",
			Context:   "certificate",
		},
	}
	for i, want := range wantSamples {
		if page.Samples[i] != want {
			t.Errorf("sample %d: %+v, want %+v", i, page.Samples[i], want)
		}
	}

	last, err := c.Search(t.Context(), testKey, "host.services.port: 102", page.Next)
	if err != nil || len(last.Results) != 2 || last.Next != "" {
		t.Errorf("last page: %+v %v", last, err)
	}
	if fake.searches[1]["page_token"] != "synthetic-page-token-2" {
		t.Errorf("page 2 sends the token: %v", fake.searches[1])
	}
	empty, err := c.Search(t.Context(), testKey, "nothing", "")
	if err != nil || empty.Total != 0 || len(empty.Results) != 0 || empty.Next != "" {
		t.Errorf("no hits: %+v %v", empty, err)
	}
	if fake.orgIDs[0] != "" {
		t.Errorf("a Free account sends no organization_id: %q", fake.orgIDs[0])
	}
}

func TestSearchWithOrganization(t *testing.T) {
	fake, c := newFake(t)
	c.organizationID = "org-1"
	if _, err := c.Search(t.Context(), testKey, "host.services.port: 102", ""); err != nil {
		t.Fatal(err)
	}
	if fake.orgIDs[0] != "org-1" {
		t.Errorf("organization_id: %q, want org-1", fake.orgIDs[0])
	}
}

func TestSearchErrors(t *testing.T) {
	fake, c := newFake(t)
	search := func() error {
		_, err := c.Search(t.Context(), testKey, "host.services.port: 102", "")
		return err
	}

	fake.status, fake.body = http.StatusUnauthorized, fixture(t, "error_401.json")
	if err := search(); !errors.Is(err, domain.ErrKeyRejected) {
		t.Errorf("401: %v", err)
	}
	fake.status, fake.body = http.StatusUnprocessableEntity, fixture(t, "error_422.json")
	var rejected domain.QueryRejectedError
	err := search()
	if !errors.As(err, &rejected) || rejected.Message != "Invalid query: unexpected token at position 10" {
		t.Errorf("422: %v", err)
	}
	fake.status, fake.body, fake.header = http.StatusTooManyRequests, "", map[string]string{"Retry-After": "7"}
	var throttled domain.PlatformThrottledError
	if err := search(); !errors.As(err, &throttled) || throttled.RetryAfter.Seconds() != 7 {
		t.Errorf("429: %v", err)
	}
	fake.header = nil
	fake.status, fake.body = http.StatusForbidden, `{"type":"about:blank","title":"Forbidden","status":403}`
	if err := search(); !errors.Is(err, domain.ErrPlatformUnreachable) ||
		!strings.Contains(err.Error(), "CENSYS_ORGANIZATION_ID") {
		t.Errorf("403: %v", err)
	}
	fake.status, fake.body = http.StatusBadGateway, "upstream down"
	if err := search(); !errors.Is(err, domain.ErrPlatformUnreachable) || !strings.Contains(err.Error(), "502") {
		t.Errorf("502: %v", err)
	}
	if err := search(); strings.Contains(err.Error(), testKey) {
		t.Errorf("an error names the token: %v", err)
	}

	unreachable := newClient("http://127.0.0.1:1", "", nil)
	if _, err := unreachable.Search(t.Context(), testKey, "x", ""); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("unreachable: %v", err)
	}
}

func TestCheckKey(t *testing.T) {
	fake, c := newFake(t)
	check, err := c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid || check.Quota != nil || check.Detail != "87 credits left, resets Dec 31." {
		t.Errorf("Free account: %+v %v", check, err)
	}
	if b := check.Balance; b == nil || b.Left != 87 || b.ResetsAt == nil || b.ResetsAt.Month() != time.December {
		t.Errorf("Free account balance: %+v", b)
	}
	c.organizationID = "org-1"
	check, err = c.CheckKey(t.Context(), testKey)
	if err != nil || !check.Valid || check.Detail != "12,500 credits left." {
		t.Errorf("organization: %+v %v", check, err)
	}
	if b := check.Balance; b == nil || b.Left != 12_500 || b.ResetsAt != nil {
		t.Errorf("organization balance: %+v", b)
	}
	fake.status, fake.body = http.StatusUnauthorized, fixture(t, "error_401.json")
	check, err = c.CheckKey(t.Context(), testKey)
	if err != nil || check.Valid || check.Detail != "Censys rejected this API key." {
		t.Errorf("rejected key: %+v %v", check, err)
	}
	fake.status, fake.body = http.StatusTooManyRequests, ""
	if _, err := c.CheckKey(t.Context(), testKey); !errors.Is(err, domain.ErrPlatformUnreachable) {
		t.Errorf("rate limited: %v", err)
	}
}

// An answer Censys sent but the SDK could not read is an unexpected answer, not "Censys answered HTTP 200"; credits
// without a result are never shown as a balance of 0.
func TestUnreadableAnswers(t *testing.T) {
	fake, c := newFake(t)
	fake.status, fake.body = http.StatusOK, `{"result": "not an object"}`
	_, err := c.Search(t.Context(), testKey, "x", "")
	if !errors.Is(err, domain.ErrPlatformUnreachable) || !strings.Contains(err.Error(), "unexpected answer") {
		t.Errorf("unreadable search answer: %v", err)
	}
	fake.body = `{}`
	check, err := c.CheckKey(t.Context(), testKey)
	if check.Valid || !errors.Is(err, domain.ErrPlatformUnreachable) ||
		!strings.Contains(err.Error(), "unexpected answer") {
		t.Errorf("credits without a result: %+v %v", check, err)
	}
}
