package homebox

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type tagRecord struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func normalizeTagsResponse(raw any) []tagRecord {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var list []tagRecord
	if err := json.Unmarshal(b, &list); err == nil {
		return filterValidTags(list)
	}
	var wrapped struct {
		Items []tagRecord `json:"items"`
	}
	if err := json.Unmarshal(b, &wrapped); err == nil {
		return filterValidTags(wrapped.Items)
	}
	return nil
}

func filterValidTags(tags []tagRecord) []tagRecord {
	out := make([]tagRecord, 0, len(tags))
	for _, t := range tags {
		if t.ID != "" && t.Name != "" {
			out = append(out, t)
		}
	}
	return out
}

// FindTagIdsByName looks up existing tags by case-insensitive name without creating anything.
func FindTagIdsByName(ctx context.Context, client *Client, names []string) (ids []string, unknown []string, err error) {
	raw, err := client.Get(ctx, "/v1/tags", nil)
	if err != nil {
		return nil, nil, err
	}
	tags := normalizeTagsResponse(raw)
	for _, name := range names {
		wanted := strings.ToLower(strings.TrimSpace(name))
		found := ""
		for _, t := range tags {
			if strings.ToLower(strings.TrimSpace(t.Name)) == wanted {
				found = t.ID
				break
			}
		}
		if found != "" {
			ids = append(ids, found)
		} else {
			unknown = append(unknown, name)
		}
	}
	return ids, unknown, nil
}

// FindOrCreateTagID finds an existing tag by case-insensitive name or creates it.
func FindOrCreateTagID(ctx context.Context, client *Client, tagName string) (string, error) {
	raw, err := client.Get(ctx, "/v1/tags", nil)
	if err != nil {
		return "", err
	}
	tags := normalizeTagsResponse(raw)
	wanted := strings.ToLower(strings.TrimSpace(tagName))
	for _, t := range tags {
		if strings.ToLower(strings.TrimSpace(t.Name)) == wanted {
			return t.ID, nil
		}
	}
	createdRaw, err := client.Post(ctx, "/v1/tags", map[string]string{"name": strings.TrimSpace(tagName)}, nil)
	if err != nil {
		return "", err
	}
	var created tagRecord
	b, _ := json.Marshal(createdRaw)
	_ = json.Unmarshal(b, &created)
	if created.ID == "" {
		return "", fmt.Errorf("Homebox did not return an id for the newly created tag %q.", tagName)
	}
	return created.ID, nil
}

// ResolveTagID resolves tagId or tagName (creating the tag by name if needed).
func ResolveTagID(ctx context.Context, client *Client, tagID, tagName string) (string, error) {
	if tagID != "" {
		return tagID, nil
	}
	if tagName != "" {
		return FindOrCreateTagID(ctx, client, tagName)
	}
	return "", fmt.Errorf("Provide either tagId or tagName.")
}
