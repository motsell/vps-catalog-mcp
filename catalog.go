package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"time"
)

const (
	catalogURL     = "https://motsell.com/catalog.json"
	maxCatalogSize = 128 << 10
)

var (
	errCatalog   = errors.New("Public VPS catalog could not be verified. See https://motsell.com/en/vps-vds or https://motsell.com/ru/vps-vds.")
	errArguments = errors.New("Invalid arguments. Choose locale ru or en, term_months 1, 3, 6 or 12, and optionally a listed plan or resource minimums.")
	pricePattern = regexp.MustCompile(`^[0-9]{1,6}\.[0-9]{2}$`)
)

type planSpec struct {
	Code           string
	CPU, RAM, Disk int
}

// The public JSON has no plan codes. These exact specifications and the
// matching order-form codes were verified against the public storefront.
// Reject an unrecognised specification rather than guessing its order link.
var knownPlans = map[[3]string]planSpec{
	{"2 CPU", "4 GB RAM", "40 GB SSD"}:   {"vps-2c4g", 2, 4, 40},
	{"4 CPU", "8 GB RAM", "80 GB SSD"}:   {"vps-4c8g-80", 4, 8, 80},
	{"8 CPU", "16 GB RAM", "160 GB SSD"}: {"vps-8c16g-160", 8, 16, 160},
}

type plan struct {
	planSpec
	offers map[int]int64
}

type catalog struct {
	generatedAt time.Time
	plans       []plan
}

type planWire struct {
	CPU    string `json:"cpu"`
	RAM    string `json:"ram"`
	Disk   string `json:"disk"`
	Offers []struct {
		Months   int    `json:"durationMonths"`
		Price    string `json:"price"`
		Currency string `json:"currency"`
	} `json:"offers"`
}

func validTerm(months int) bool {
	return months == 1 || months == 3 || months == 6 || months == 12
}

func cents(value string) (int64, bool) {
	if !pricePattern.MatchString(value) {
		return 0, false
	}
	dollars, err := strconv.ParseInt(value[:len(value)-3], 10, 64)
	if err != nil {
		return 0, false
	}
	fraction, err := strconv.ParseInt(value[len(value)-2:], 10, 64)
	if err != nil || dollars*100+fraction == 0 {
		return 0, false
	}
	return dollars*100 + fraction, true
}

func parseCatalog(data []byte, now time.Time) (catalog, error) {
	var wire struct {
		GeneratedAt string `json:"generatedAt"`
		Source      string `json:"source"`
		VPS         *struct {
			Available *bool      `json:"available"`
			Plans     []planWire `json:"plans"`
		} `json:"vps"`
	}
	if len(data) > maxCatalogSize || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || json.Unmarshal(data, &wire) != nil {
		return catalog{}, errCatalog
	}
	generated, err := time.Parse(time.RFC3339Nano, wire.GeneratedAt)
	if err != nil || generated.Before(now.Add(-24*time.Hour)) || generated.After(now.Add(5*time.Minute)) || wire.Source != "Live MOTSELL public catalog" {
		return catalog{}, errCatalog
	}
	// This flag means the public price catalog contains active offers. It is
	// not a capacity check. It is never returned as an availability claim.
	if wire.VPS == nil || wire.VPS.Available == nil || !*wire.VPS.Available || len(wire.VPS.Plans) == 0 || len(wire.VPS.Plans) > len(knownPlans) {
		return catalog{}, errCatalog
	}
	out := catalog{generatedAt: generated.UTC(), plans: make([]plan, 0, len(wire.VPS.Plans))}
	seen := make(map[string]bool)
	for _, item := range wire.VPS.Plans {
		spec, ok := knownPlans[[3]string{item.CPU, item.RAM, item.Disk}]
		if !ok || seen[spec.Code] || len(item.Offers) == 0 || len(item.Offers) > 4 {
			return catalog{}, errCatalog
		}
		seen[spec.Code] = true
		p := plan{planSpec: spec, offers: make(map[int]int64, len(item.Offers))}
		for _, offer := range item.Offers {
			price, ok := cents(offer.Price)
			if !ok || offer.Currency != "USD" || !validTerm(offer.Months) || p.offers[offer.Months] != 0 {
				return catalog{}, errCatalog
			}
			p.offers[offer.Months] = price
		}
		out.plans = append(out.plans, p)
	}
	return out, nil
}

// The production transport does not consult environment proxy variables and
// uses the standard TLS trust store. All callers share a fixed URL.
func catalogClient(transport http.RoundTripper) *http.Client {
	if transport == nil {
		transport = &http.Transport{
			DialContext:            (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
			ForceAttemptHTTP2:      false,
			TLSNextProto:           make(map[string]func(string, *tls.Conn) http.RoundTripper),
			TLSHandshakeTimeout:    4 * time.Second,
			ResponseHeaderTimeout:  5 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxIdleConnsPerHost:    2,
			MaxIdleConns:           2,
			MaxResponseHeaderBytes: 64 << 10,
		}
	}
	return &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetchCatalog(ctx context.Context, client *http.Client) (catalog, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalogURL, nil)
	if err != nil {
		return catalog{}, errCatalog
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := client.Do(req)
	if err != nil {
		return catalog{}, errCatalog
	}
	defer resp.Body.Close()
	mediaType, _, mimeErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || mimeErr != nil || mediaType != "application/json" || resp.ContentLength > maxCatalogSize {
		return catalog{}, errCatalog
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogSize+1))
	if err != nil || len(data) > maxCatalogSize {
		return catalog{}, errCatalog
	}
	return parseCatalog(data, time.Now())
}

type query struct {
	Locale     string
	TermMonths int
	PlanCode   string
	MinCPU     int
	MinRAM     int
	MinDisk    int
}

func decodeQuery(data json.RawMessage) (query, error) {
	var fields map[string]json.RawMessage
	var q query
	if len(data) > 1024 || !bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) || json.Unmarshal(data, &fields) != nil {
		return q, errArguments
	}
	for key, value := range fields {
		var target any
		switch key {
		case "locale":
			target = &q.Locale
		case "term_months":
			target = &q.TermMonths
		case "plan_code":
			target = &q.PlanCode
		case "min_cpu":
			target = &q.MinCPU
		case "min_ram_gb":
			target = &q.MinRAM
		case "min_disk_gb":
			target = &q.MinDisk
		default:
			return query{}, errArguments
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, target) != nil {
			return query{}, errArguments
		}
	}
	if (q.Locale != "ru" && q.Locale != "en") || !validTerm(q.TermMonths) || q.MinCPU < 0 || q.MinCPU > 128 || q.MinRAM < 0 || q.MinRAM > 1024 || q.MinDisk < 0 || q.MinDisk > 16384 {
		return query{}, errArguments
	}
	if _, exists := fields["plan_code"]; exists {
		switch q.PlanCode {
		case "vps-2c4g", "vps-4c8g-80", "vps-8c16g-160":
		default:
			return query{}, errArguments
		}
	}
	return q, nil
}

type match struct {
	PlanCode    string `json:"plan_code"`
	CPU         int    `json:"cpu"`
	RAMGB       int    `json:"ram_gb"`
	DiskGB      int    `json:"disk_gb"`
	TotalCents  int64  `json:"total_usd_cents"`
	PurchaseURL string `json:"purchase_url"`
}

type result struct {
	SourceURL          string  `json:"source_url"`
	CatalogGeneratedAt string  `json:"catalog_generated_at"`
	Currency           string  `json:"currency"`
	TermMonths         int     `json:"term_months"`
	Matches            []match `json:"matches"`
	Note               string  `json:"note"`
}

func purchaseLink(locale, code string) string {
	return (&url.URL{Scheme: "https", Host: "motsell.com", Path: "/" + locale + "/vps-vds", Fragment: "order", RawQuery: url.Values{
		"plan": {code}, "utm_source": {"mcp_registry"}, "utm_medium": {"tool"}, "utm_campaign": {"vps_catalog"},
	}.Encode()}).String()
}

func selectPlans(c catalog, q query) result {
	out := result{SourceURL: catalogURL, CatalogGeneratedAt: c.generatedAt.Format(time.RFC3339), Currency: "USD", TermMonths: q.TermMonths, Matches: []match{}}
	if q.Locale == "ru" {
		out.Note = "Цена в USD за выбранный срок. Это не проверка наличия или итоговой суммы оплаты. По ссылке выбран тариф; срок аренды выберите заново перед оплатой."
	} else {
		out.Note = "Price in USD for the selected term. This is not a stock check or a checkout quote. The link selects the plan; choose the rental term again and confirm the final amount."
	}
	for _, p := range c.plans {
		price, ok := p.offers[q.TermMonths]
		if !ok || q.PlanCode != "" && q.PlanCode != p.Code || p.CPU < q.MinCPU || p.RAM < q.MinRAM || p.Disk < q.MinDisk {
			continue
		}
		out.Matches = append(out.Matches, match{PlanCode: p.Code, CPU: p.CPU, RAMGB: p.RAM, DiskGB: p.Disk, TotalCents: price, PurchaseURL: purchaseLink(q.Locale, p.Code)})
	}
	sort.Slice(out.Matches, func(i, j int) bool {
		if out.Matches[i].TotalCents != out.Matches[j].TotalCents {
			return out.Matches[i].TotalCents < out.Matches[j].TotalCents
		}
		return out.Matches[i].PlanCode < out.Matches[j].PlanCode
	})
	return out
}
