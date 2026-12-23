package homebox

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// SpendFilters narrows which items are included in ComputeSpendSummary.
type SpendFilters struct {
	StartDate   string
	EndDate     string
	LocationIDs []string
	TagIDs      []string
}

// SpendBucket aggregates purchase spend for a single vendor, location, tag, or month.
type SpendBucket struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Total float64 `json:"total"`
	Count int     `json:"count"`
}

// SpendSummary is the structured output of ComputeSpendSummary.
type SpendSummary struct {
	Scanned    int           `json:"scanned"`
	Matched    int           `json:"matched"`
	TotalSpend float64       `json:"totalSpend"`
	ByVendor   []SpendBucket `json:"byVendor"`
	ByLocation []SpendBucket `json:"byLocation"`
	ByTag      []SpendBucket `json:"byTag"`
	ByMonth    []SpendBucket `json:"byMonth"`
}

func paginateEntities(ctx context.Context, client *Client, baseQuery url.Values) ([]EntityOut, error) {
	var out []EntityOut
	for page := 1; ; page++ {
		q := url.Values{}
		for k, vals := range baseQuery {
			q[k] = append([]string(nil), vals...)
		}
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", "200")
		raw, err := client.Get(ctx, "/v1/entities", q)
		if err != nil {
			return nil, err
		}
		batch := extractEntityList(raw)
		out = append(out, batch...)
		if len(batch) < 200 {
			break
		}
	}
	return out, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func addToBucket(buckets map[string]*SpendBucket, key, label string, amount float64) {
	if existing, ok := buckets[key]; ok {
		existing.Total += amount
		existing.Count++
	} else {
		buckets[key] = &SpendBucket{Key: key, Label: label, Total: amount, Count: 1}
	}
}

func topBuckets(buckets map[string]*SpendBucket, topN int) []SpendBucket {
	list := make([]SpendBucket, 0, len(buckets))
	for _, b := range buckets {
		list = append(list, *b)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].Total > list[j].Total
	})
	if len(list) > topN {
		list = list[:topN]
	}
	for i := range list {
		list[i].Total = round2(list[i].Total)
	}
	return list
}

// ComputeSpendSummary aggregates purchase spending across the inventory.
func ComputeSpendSummary(ctx context.Context, client *Client, filters SpendFilters, topN int) (*SpendSummary, error) {
	if topN <= 0 {
		topN = 20
	}

	q := url.Values{}
	q.Set("isLocation", "false")
	for _, tid := range filters.TagIDs {
		q.Add("tags", tid)
	}
	for _, lid := range filters.LocationIDs {
		q.Add("parentIds", lid)
	}

	candidates, err := paginateEntities(ctx, client, q)
	if err != nil {
		return nil, err
	}
	var candidateIDs []string
	for _, e := range candidates {
		if e.ID != "" && (e.EntityType == nil || !e.EntityType.IsLocation) {
			candidateIDs = append(candidateIDs, e.ID)
		}
	}

	details := make([]EntityOut, len(candidateIDs))
	const batchSize = 10
	for start := 0; start < len(candidateIDs); start += batchSize {
		end := start + batchSize
		if end > len(candidateIDs) {
			end = len(candidateIDs)
		}
		var wg sync.WaitGroup
		var firstErr error
		var errMu sync.Mutex
		for i := start; i < end; i++ {
			wg.Add(1)
			go func(idx int, id string) {
				defer wg.Done()
				var detail EntityOut
				if err := client.GetJSON(ctx, "/v1/entities/"+id, nil, &detail); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					return
				}
				details[idx] = detail
			}(i, candidateIDs[i])
		}
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
	}

	hasStart := false
	var startMs int64
	if filters.StartDate != "" {
		if t, ok := parseFlexibleDate(filters.StartDate); ok {
			startMs = t.UnixMilli()
			hasStart = true
		}
	}
	hasEnd := false
	var endMs int64
	if filters.EndDate != "" {
		if t, ok := parseFlexibleDate(filters.EndDate); ok {
			endMs = t.UnixMilli()
			hasEnd = true
		}
	}

	var withPurchase []EntityOut
	for _, item := range details {
		if item.PurchasePrice == nil || *item.PurchasePrice <= 0 {
			continue
		}
		if hasStart || hasEnd {
			if item.PurchaseDate == nil || *item.PurchaseDate == "" {
				continue
			}
			t, ok := parseFlexibleDate(*item.PurchaseDate)
			if !ok {
				continue
			}
			ms := t.UnixMilli()
			if hasStart && ms < startMs {
				continue
			}
			if hasEnd && ms > endMs {
				continue
			}
		}
		withPurchase = append(withPurchase, item)
	}

	locIDsWanted := make(map[string]bool)
	tagIDsWanted := make(map[string]bool)
	for _, item := range withPurchase {
		if item.Parent != nil && item.Parent.ID != "" {
			locIDsWanted[item.Parent.ID] = true
		}
		for _, tag := range item.Tags {
			if tag.ID != "" {
				tagIDsWanted[tag.ID] = true
			}
		}
	}

	locNames := make(map[string]string)
	tagNames := make(map[string]string)
	var lookupErr error
	var wg sync.WaitGroup
	var mu sync.Mutex

	if len(locIDsWanted) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lq := url.Values{}
			lq.Set("isLocation", "true")
			locs, err := paginateEntities(ctx, client, lq)
			if err != nil {
				mu.Lock()
				if lookupErr == nil {
					lookupErr = err
				}
				mu.Unlock()
				return
			}
			for _, l := range locs {
				if l.ID != "" && locIDsWanted[l.ID] {
					name := l.ID
					if l.Name != nil && *l.Name != "" {
						name = *l.Name
					}
					locNames[l.ID] = name
				}
			}
		}()
	}

	if len(tagIDsWanted) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, err := client.Get(ctx, "/v1/tags", nil)
			if err != nil {
				mu.Lock()
				if lookupErr == nil {
					lookupErr = err
				}
				mu.Unlock()
				return
			}
			b, _ := json.Marshal(raw)
			var list []tagRecord
			if err := json.Unmarshal(b, &list); err != nil {
				var wrapped struct {
					Items []tagRecord `json:"items"`
				}
				_ = json.Unmarshal(b, &wrapped)
				list = wrapped.Items
			}
			for _, t := range list {
				if t.ID != "" && tagIDsWanted[t.ID] {
					name := t.ID
					if t.Name != "" {
						name = t.Name
					}
					tagNames[t.ID] = name
				}
			}
		}()
	}
	wg.Wait()
	if lookupErr != nil {
		return nil, lookupErr
	}

	byVendor := make(map[string]*SpendBucket)
	byLocation := make(map[string]*SpendBucket)
	byTag := make(map[string]*SpendBucket)
	byMonth := make(map[string]*SpendBucket)
	totalSpend := 0.0

	for _, item := range withPurchase {
		amount := *item.PurchasePrice
		totalSpend += amount

		vendor := "(unknown vendor)"
		if item.PurchaseFrom != nil && strings.TrimSpace(*item.PurchaseFrom) != "" {
			vendor = strings.TrimSpace(*item.PurchaseFrom)
		}
		addToBucket(byVendor, vendor, vendor, amount)

		locKey := "(no location)"
		locLabel := "(no location)"
		if item.Parent != nil && item.Parent.ID != "" {
			locKey = item.Parent.ID
			if n, ok := locNames[locKey]; ok {
				locLabel = n
			} else {
				locLabel = locKey
			}
		}
		addToBucket(byLocation, locKey, locLabel, amount)

		if len(item.Tags) == 0 {
			addToBucket(byTag, "(no tag)", "(no tag)", amount)
		} else {
			// Equal-split allocation across all tags on the item.
			share := amount / float64(len(item.Tags))
			for _, t := range item.Tags {
				label := t.ID
				if n, ok := tagNames[t.ID]; ok {
					label = n
				}
				addToBucket(byTag, t.ID, label, share)
			}
		}

		if item.PurchaseDate != nil && *item.PurchaseDate != "" {
			if t, ok := parseFlexibleDate(*item.PurchaseDate); ok {
				mk := t.UTC().Format("2006-01")
				addToBucket(byMonth, mk, mk, amount)
			}
		}
	}

	months := make([]SpendBucket, 0, len(byMonth))
	for _, b := range byMonth {
		months = append(months, SpendBucket{
			Key:   b.Key,
			Label: b.Label,
			Total: round2(b.Total),
			Count: b.Count,
		})
	}
	sort.Slice(months, func(i, j int) bool {
		return months[i].Key < months[j].Key
	})

	return &SpendSummary{
		Scanned:    len(candidateIDs),
		Matched:    len(withPurchase),
		TotalSpend: round2(totalSpend),
		ByVendor:   topBuckets(byVendor, topN),
		ByLocation: topBuckets(byLocation, topN),
		ByTag:      topBuckets(byTag, topN),
		ByMonth:    months,
	}, nil
}
