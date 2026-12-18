//go:build livecatalog

package main

import (
	"context"
	"testing"
	"time"
)

// Deliberate one-shot read-only check. Default tests never use the network.
func TestLivePublicCatalog(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := fetchCatalog(ctx, catalogClient(nil))
	if err != nil {
		t.Fatal(err)
	}
	r := selectPlans(c, query{Locale: "en", TermMonths: 1})
	if len(r.Matches) == 0 {
		t.Fatal("no current monthly offer")
	}
	t.Logf("public catalog verified: %s, %d plans, %d monthly offers", r.CatalogGeneratedAt, len(c.plans), len(r.Matches))
}
