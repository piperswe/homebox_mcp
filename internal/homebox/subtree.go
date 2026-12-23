package homebox

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

// SubtreeResult holds the non-location items discovered under a root entity.
type SubtreeResult struct {
	Items     []EntityOut
	Truncated bool
}

func fetchChildrenPage(ctx context.Context, client *Client, parentIDs []string, page int) ([]EntityOut, error) {
	q := url.Values{}
	for _, pid := range parentIDs {
		q.Add("parentIds", pid)
	}
	q.Set("page", strconv.Itoa(page))
	q.Set("pageSize", "200")

	raw, err := client.Get(ctx, "/v1/entities", q)
	if err != nil {
		return nil, err
	}
	return extractEntityList(raw), nil
}

func extractEntityList(raw any) []EntityOut {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var list []EntityOut
	if err := json.Unmarshal(b, &list); err == nil {
		return list
	}
	var wrapped struct {
		Items []EntityOut `json:"items"`
	}
	if err := json.Unmarshal(b, &wrapped); err == nil {
		return wrapped.Items
	}
	return nil
}

// DiscoverDescendants breadth-first collects everything nested under rootID,
// stopping at maxItems and filtering out locations from the returned slice.
func DiscoverDescendants(ctx context.Context, client *Client, rootID string, maxItems int) (*SubtreeResult, error) {
	var root EntityOut
	if err := client.GetJSON(ctx, "/v1/entities/"+rootID, nil, &root); err != nil {
		return nil, err
	}

	collected := make(map[string]EntityOut)
	var order []string
	if root.ID != "" {
		collected[root.ID] = root
		order = append(order, root.ID)
	}

	frontier := []string{rootID}
	truncated := false

	for len(frontier) > 0 && !truncated {
		var nextFrontier []string
		page := 1
		for {
			children, err := fetchChildrenPage(ctx, client, frontier, page)
			if err != nil {
				return nil, err
			}
			if len(children) == 0 {
				break
			}
			for _, child := range children {
				if child.ID == "" {
					continue
				}
				if _, exists := collected[child.ID]; exists {
					continue
				}
				if len(collected) >= maxItems {
					truncated = true
					break
				}
				collected[child.ID] = child
				order = append(order, child.ID)
				nextFrontier = append(nextFrontier, child.ID)
			}
			if truncated || len(children) < 200 {
				break
			}
			page++
		}
		frontier = nextFrontier
	}

	items := make([]EntityOut, 0, len(order))
	for _, id := range order {
		e := collected[id]
		if e.EntityType != nil && e.EntityType.IsLocation {
			continue
		}
		items = append(items, e)
	}
	return &SubtreeResult{Items: items, Truncated: truncated}, nil
}
