package homebox

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/piperswe/homebox_mcp/internal/config"
)

func TestLevenshteinAndClosestId(t *testing.T) {
	if d := Levenshtein("kitten", "sitting"); d != 3 {
		t.Fatalf("expected 3, got %d", d)
	}
	candidates := []IdCandidate{
		{ID: "123e4567-e89b-12d3-a456-426614174000", Name: "Drill"},
		{ID: "ffffffff-ffff-ffff-ffff-ffffffffffff", Name: "Hammer"},
	}
	got := FindClosestId("123e4567-e89b-12d3-a456-426614174001", candidates)
	if got == nil || got.Name != "Drill" {
		t.Fatalf("expected Drill suggestion, got %+v", got)
	}
	if far := FindClosestId("00000000-0000-0000-0000-000000000000", candidates); far != nil {
		t.Fatalf("expected nil for distant id, got %+v", far)
	}
}

func TestSearchTermsAndTags(t *testing.T) {
	terms := BuildSearchTerms("red bike", []string{"road cycle"})
	joined := strings.Join(terms, "|")
	for _, want := range []string{"red bike", "red bicycle", "red bici", "red bicicleta", "road cycle"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected %q in %v", want, terms)
		}
	}

	tags := []any{
		map[string]any{"id": "t1", "name": "Art"},
		map[string]any{"id": "t2", "name": "Bicycle"},
	}
	found := FindRelevantTags(tags, []string{"cart", "red bicycle"})
	if len(found) != 1 || found[0].ID != "t2" {
		t.Fatalf("expected only Bicycle tag, got %+v", found)
	}

	merged := MergeEntitySearchResults([]map[string]any{
		{"items": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}, "total": 2},
		{"items": []any{map[string]any{"id": "b"}, map[string]any{"id": "c"}}},
	}, terms)
	if len(merged["items"].([]any)) != 3 {
		t.Fatalf("expected 3 deduplicated items, got %v", merged["items"])
	}
}

func TestDeepSearchMatching(t *testing.T) {
	item := map[string]any{
		"name":          "Café Grinder",
		"purchasePrice": float64(250),
		"purchaseDate":  "2025-03-10",
		"fields": []any{
			map[string]any{"name": "Voltage", "type": "number", "numberValue": float64(120)},
		},
	}
	if !MatchesDeepSearch(item, "cafe", nil, "all") {
		t.Fatal("expected accent-insensitive match")
	}
	if !MatchesDeepSearch(item, "", []DeepSearchFilter{
		{Field: "purchasePrice", Operator: "gte", Value: float64(200)},
		{Field: "Voltage", Operator: "equals", Value: float64(120)},
	}, "all") {
		t.Fatal("expected structured filter match")
	}
	if MatchesDeepSearch(item, "", []DeepSearchFilter{
		{Field: "purchasePrice", Operator: "lt", Value: float64(100)},
	}, "all") {
		t.Fatal("expected filter mismatch")
	}
}

func TestChartsPNG(t *testing.T) {
	buckets := []SpendBucket{
		{Key: "amazon", Label: "Amazon", Total: 120.5, Count: 2},
		{Key: "home-depot", Label: "Home Depot Long Name", Total: 340, Count: 1},
	}
	bar, err := RenderBarChartPNG("Spend by vendor", buckets)
	if err != nil {
		t.Fatalf("RenderBarChartPNG failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(bar))
	if err != nil || img.Bounds().Dx() != chartWidth || img.Bounds().Dy() != chartHeight {
		t.Fatalf("invalid bar PNG: err=%v bounds=%v", err, img.Bounds())
	}

	line, err := RenderLineChartPNG("Spend over time", buckets)
	if err != nil {
		t.Fatalf("RenderLineChartPNG failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(line)); err != nil {
		t.Fatalf("invalid line PNG: %v", err)
	}
}

func TestLabelSheetPDF(t *testing.T) {
	entries := []LabelEntry{
		{URL: "https://hb.example.com/item/123", Caption: "Cordless Drill!", Kind: "item"},
	}
	if fn := LabelSheetFilename(entries); fn != "Cordless-Drill-qr.pdf" {
		t.Fatalf("unexpected filename: %q", fn)
	}
	if fn := LabelSheetFilename([]LabelEntry{entries[0], {URL: "https://hb.example.com/item/456", Caption: "Saw", Kind: "item"}}); fn != "qr-sheet.pdf" {
		t.Fatalf("unexpected multi filename: %q", fn)
	}
	pdfBytes, err := GenerateLabelSheetPDF(entries, 5, "luisriverag")
	if err != nil {
		t.Fatalf("GenerateLabelSheetPDF failed: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("expected PDF header, got %q", pdfBytes[:min(8, len(pdfBytes))])
	}
}

func TestClientAuthRefreshAndSuggestion(t *testing.T) {
	logins := 0
	var lastAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/users/login":
			logins++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": "Bearer tok-" + string(rune('0'+logins)),
			})
		case "/api/v1/entities":
			lastAuth = r.Header.Get("Authorization")
			if lastAuth == "Bearer tok-1" && r.URL.Query().Get("retryTest") == "1" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []any{
					map[string]any{"id": "123e4567-e89b-12d3-a456-426614174000", "name": "Drill"},
				},
			})
		case "/api/v1/entities/123e4567-e89b-12d3-a456-426614174001":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "not found"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Homebox: config.HomeboxConfig{
			URL:      srv.URL,
			WebURL:   srv.URL,
			Username: "u",
			Password: "p",
		},
	}
	client := NewClient(cfg)
	ctx := context.Background()

	q := url.Values{}
	q.Set("retryTest", "1")
	if _, err := client.Get(ctx, "/v1/entities", q); err != nil {
		t.Fatalf("expected 401 retry to succeed, got %v", err)
	}
	if logins != 2 {
		t.Fatalf("expected 2 logins after refresh, got %d", logins)
	}
	if lastAuth != "Bearer tok-2" {
		t.Fatalf("expected single Bearer prefix, got %q", lastAuth)
	}

	_, err := client.Get(ctx, "/v1/entities/123e4567-e89b-12d3-a456-426614174001", nil)
	if err == nil || !strings.Contains(err.Error(), "123e4567-e89b-12d3-a456-426614174000") {
		t.Fatalf("expected closest id suggestion in error, got %v", err)
	}
}
