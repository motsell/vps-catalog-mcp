package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const extraText = "synthetic-untrusted-text"

func fixtureCatalog(at time.Time) string {
	return fmt.Sprintf(`{"generatedAt":%q,"source":"Live MOTSELL public catalog","vps":{"available":true,"url":"https://example.invalid/ignore","plans":[
	{"name":"synthetic-untrusted-text","cpu":"2 CPU","ram":"4 GB RAM","disk":"40 GB SSD","offers":[{"durationMonths":1,"price":"10.90","currency":"USD"},{"durationMonths":3,"price":"32.70","currency":"USD"},{"durationMonths":6,"price":"65.40","currency":"USD"},{"durationMonths":12,"price":"130.80","currency":"USD"}]},
	{"cpu":"4 CPU","ram":"8 GB RAM","disk":"80 GB SSD","offers":[{"durationMonths":1,"price":"16.90","currency":"USD"},{"durationMonths":3,"price":"50.70","currency":"USD"},{"durationMonths":6,"price":"101.40","currency":"USD"},{"durationMonths":12,"price":"202.80","currency":"USD"}]},
	{"cpu":"8 CPU","ram":"16 GB RAM","disk":"160 GB SSD","offers":[{"durationMonths":1,"price":"32.90","currency":"USD"},{"durationMonths":3,"price":"98.70","currency":"USD"},{"durationMonths":6,"price":"197.40","currency":"USD"},{"durationMonths":12,"price":"394.80","currency":"USD"}]}
	]},"proxies":{"products":[{"name":"synthetic-untrusted-text"}]}}`, at.Format(time.RFC3339Nano))
}

func TestCatalogSelection(t *testing.T) {
	now := time.Now()
	c, err := parseCatalog([]byte(fixtureCatalog(now)), now)
	if err != nil {
		t.Fatal(err)
	}
	all := selectPlans(c, query{Locale: "en", TermMonths: 1})
	if len(all.Matches) != 3 || all.Matches[0].TotalCents != 1090 || all.Matches[2].TotalCents != 3290 || all.Currency != "USD" || all.SourceURL != catalogURL {
		t.Fatal("incorrect plan or cents")
	}
	filtered := selectPlans(c, query{Locale: "ru", TermMonths: 3, MinCPU: 4, MinRAM: 8, MinDisk: 80})
	if len(filtered.Matches) != 2 || filtered.Matches[0].TotalCents != 5070 || filtered.Matches[1].TotalCents != 9870 {
		t.Fatal("incorrect resource filter or term")
	}
	for _, value := range []result{all, filtered} {
		data, err := json.Marshal(value)
		if err != nil || strings.Contains(string(data), extraText) || strings.Contains(string(data), "example.invalid") || strings.Contains(string(data), `"available"`) {
			t.Fatal("untrusted field or availability leaked")
		}
		for _, m := range value.Matches {
			u, err := url.Parse(m.PurchaseURL)
			if err != nil || u.Host != "motsell.com" || u.Scheme != "https" || u.Fragment != "order" || u.Query().Get("plan") != m.PlanCode || u.Query().Get("term") != "" || u.Query().Get("utm_source") != "mcp_registry" {
				t.Fatal("incorrect purchase URL")
			}
		}
	}
	if !strings.Contains(all.Matches[0].PurchaseURL, "/en/vps-vds?") || !strings.Contains(filtered.Matches[0].PurchaseURL, "/ru/vps-vds?") {
		t.Fatal("incorrect locale")
	}
	selected := selectPlans(c, query{Locale: "en", TermMonths: 12, PlanCode: "vps-8c16g-160"})
	if len(selected.Matches) != 1 || selected.Matches[0].TotalCents != 39480 {
		t.Fatal("specific plan or term incorrect")
	}
	noMatch := selectPlans(c, query{Locale: "en", TermMonths: 1, MinRAM: 32})
	if noMatch.Matches == nil || len(noMatch.Matches) != 0 {
		t.Fatal("no-fit result must be empty array")
	}
}

func TestInvalidCatalog(t *testing.T) {
	now := time.Now()
	valid := fixtureCatalog(now)
	for _, tc := range []struct{ name, data string }{
		{"invalid JSON", "{"},
		{"wrong root", "[]"},
		{"untrusted source", strings.Replace(valid, "Live MOTSELL public catalog", extraText, 1)},
		{"stale", fixtureCatalog(now.Add(-25 * time.Hour))},
		{"future", fixtureCatalog(now.Add(6 * time.Minute))},
		{"no active catalog", strings.Replace(valid, `"available":true`, `"available":false`, 1)},
		{"unknown plan", strings.Replace(valid, "2 CPU", "3 CPU", 1)},
		{"duplicate term", strings.Replace(valid, `"durationMonths":3`, `"durationMonths":1`, 1)},
		{"unsupported term", strings.Replace(valid, `"durationMonths":3`, `"durationMonths":2`, 1)},
		{"wrong currency", strings.Replace(valid, `"USD"`, `"EUR"`, 1)},
		{"malformed price", strings.Replace(valid, "10.90", "10.9", 1)},
		{"negative price", strings.Replace(valid, "10.90", "-1.00", 1)},
		{"zero price", strings.Replace(valid, "10.90", "0.00", 1)},
		{"oversized input", strings.Repeat("x", maxCatalogSize+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseCatalog([]byte(tc.data), now); err != errCatalog {
				t.Fatal("invalid catalog accepted", err)
			}
		})
	}
}

func TestDecodeQuery(t *testing.T) {
	q, err := decodeQuery(json.RawMessage(`{"locale":"en","term_months":6,"plan_code":"vps-4c8g-80","min_cpu":4,"min_ram_gb":8,"min_disk_gb":80}`))
	if err != nil || q != (query{Locale: "en", TermMonths: 6, PlanCode: "vps-4c8g-80", MinCPU: 4, MinRAM: 8, MinDisk: 80}) {
		t.Fatal("valid query rejected", err)
	}
	for _, data := range []string{
		`null`, `{}`, `{"locale":"en"}`, `{"locale":"en","term_months":null}`, `{"locale":"RU","term_months":1}`,
		`{"locale":"en","term_months":2}`, `{"locale":"en","term_months":1.5}`, `{"locale":"en","term_months":"1"}`,
		`{"locale":"en","term_months":1,"min_cpu":-1}`, `{"locale":"en","term_months":1,"min_ram_gb":1025}`,
		`{"locale":"en","term_months":1,"min_disk_gb":null}`, `{"locale":"en","term_months":1,"plan_code":""}`,
		`{"locale":"en","term_months":1,"plan_code":"synthetic-untrusted-text"}`, `{"locale":"en","term_months":1,"url":"https://example.invalid"}`,
		`{"locale":"en","term_months":1,"file":"synthetic-untrusted-text"}`, `{"Locale":"en","term_months":1}`, strings.Repeat("x", 1025),
	} {
		if _, err := decodeQuery(json.RawMessage(data)); err != errArguments {
			t.Fatal("invalid arguments accepted", err)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fixtureResponse(status int, contentType, body string, length int64) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: length}
}

func fixtureClient(t *testing.T, calls *int) *http.Client {
	t.Helper()
	return catalogClient(transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != catalogURL || req.Method != http.MethodGet || req.Header.Get("Authorization") != "" || req.Body != nil || req.Header.Get("Accept") != "application/json" {
			t.Error("unexpected origin, method or headers")
		}
		if calls != nil {
			*calls++
		}
		return fixtureResponse(200, "application/json", fixtureCatalog(time.Now()), -1), nil
	}))
}

func TestHTTPBoundary(t *testing.T) {
	calls := 0
	if _, err := fetchCatalog(context.Background(), fixtureClient(t, &calls)); err != nil || calls != 1 {
		t.Fatal("mock GET failed", err)
	}
	for _, tc := range []struct {
		status      int
		contentType string
		body        string
		length      int64
	}{
		{302, "application/json", extraText, -1},
		{500, "application/json", extraText, -1},
		{200, "text/html", fixtureCatalog(time.Now()), -1},
		{200, "application/json", "{}", maxCatalogSize + 1},
		{200, "application/json", strings.Repeat("x", maxCatalogSize+1), -1},
	} {
		calls := 0
		client := catalogClient(transportFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if req.URL.String() != catalogURL {
				t.Fatal("redirect escaped fixed URL")
			}
			resp := fixtureResponse(tc.status, tc.contentType, tc.body, tc.length)
			resp.Header.Set("Location", "https://example.invalid")
			return resp, nil
		}))
		if _, err := fetchCatalog(context.Background(), client); err != errCatalog || calls != 1 {
			t.Fatal("invalid response or redirect accepted", err)
		}
	}
	client := catalogClient(nil)
	tr := client.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.TLSClientConfig != nil || tr.ForceAttemptHTTP2 || tr.TLSNextProto == nil || client.Timeout != 8*time.Second || tr.MaxResponseHeaderBytes != 64<<10 {
		t.Fatal("unexpected production transport")
	}
}
