package homebox

import (
	"context"
	"sort"
	"sync"
)

// EntityTypeSummary represents a Homebox entity type (item, location, or custom template).
type EntityTypeSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	IsLocation  bool   `json:"isLocation,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"createdAt,omitempty"`
}

// EntityTypesCache caches /v1/entity-types for the lifetime of the process.
type EntityTypesCache struct {
	mu    sync.Mutex
	types []EntityTypeSummary
}

// ListEntityTypes returns the cached list of entity types, fetching once if needed.
func (c *EntityTypesCache) ListEntityTypes(ctx context.Context, client *Client) ([]EntityTypeSummary, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.types != nil {
		return c.types, nil
	}
	var types []EntityTypeSummary
	if err := client.GetJSON(ctx, "/v1/entity-types", nil, &types); err != nil {
		return nil, err
	}
	if types == nil {
		types = []EntityTypeSummary{}
	}
	c.types = types
	return c.types, nil
}

// ResolveEntityTypeID resolves the earliest-created entity type matching kind
// ("item" or "location") unless explicitID is provided.
func (c *EntityTypesCache) ResolveEntityTypeID(ctx context.Context, client *Client, kind, explicitID string) (string, error) {
	if explicitID != "" {
		return explicitID, nil
	}
	types, err := c.ListEntityTypes(ctx, client)
	if err != nil {
		return "", err
	}
	wantLocation := kind == "location"
	var matches []EntityTypeSummary
	for _, t := range types {
		if t.IsLocation == wantLocation {
			matches = append(matches, t)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].CreatedAt < matches[j].CreatedAt
	})
	if len(matches) == 0 {
		return "", nil
	}
	return matches[0].ID, nil
}
