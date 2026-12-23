package tools

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

type bulkItemResult struct {
	ID     string `json:"id"`
	Name   string `json:"name,omitempty"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

func actionTools(env *Env) []ToolDef {
	maxItems := env.Config.MaxBulkActionItems
	return []ToolDef{
		{
			Name:        "actions_ensure_asset_ids",
			Description: "Bulk action: ensure every item in the inventory has an asset ID assigned.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/actions/ensure-asset-ids", nil, nil)
			},
		},
		{
			Name:        "actions_ensure_import_refs",
			Description: "Bulk action: ensure every item in the inventory has an import reference assigned.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/actions/ensure-import-refs", nil, nil)
			},
		},
		{
			Name:        "actions_set_primary_photos",
			Description: "Bulk action: set the first photo attachment of each item as its primary photo.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/actions/set-primary-photos", nil, nil)
			},
		},
		{
			Name:        "actions_zero_item_time_fields",
			Description: "Bulk action: reset all item date/time fields to the start of their day.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/actions/zero-item-time-fields", nil, nil)
			},
		},
		{
			Name:        "actions_create_missing_thumbnails",
			Description: "Bulk action: generate thumbnails for item photos that don't have one yet.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/actions/create-missing-thumbnails", nil, nil)
			},
		},
		{
			Name:        "actions_tag_subtree",
			Description: fmt.Sprintf("Bulk action: add a tag to an item and everything nested under it (recursively, following the same parent/child relationship items_patch's parentId writes and items_list's parentIds filters read) -- e.g. tag a toolbox and every tool inside it. Pass tagId for an existing tag (from tags_list), or tagName to find-or-create one by name. Set dryRun to preview affected items without writing. Capped at %d items (MAX_BULK_ACTION_ITEMS); the result's truncated field is true if the subtree is larger, in which case only the first items discovered were processed.", maxItems),
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"rootId":  propSafeID("Item UUID to tag, along with everything nested under it"),
				"tagId":   propSafeID("Existing tag UUID to add"),
				"tagName": map[string]any{"type": "string", "minLength": 1, "maxLength": 255, "description": "Tag name to find or create, used when tagId is not supplied"},
				"dryRun":  propBool("Preview affected items without making changes"),
			}, "rootId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				rootID, err := requireSafeID(args, "rootId")
				if err != nil {
					return nil, err
				}
				tagID, err := optionalSafeID(args, "tagId")
				if err != nil {
					return nil, err
				}
				tagName, _ := getString(args, "tagName")
				dryRun, _ := getBool(args, "dryRun")

				resolvedTagID, err := homebox.ResolveTagID(ctx, env.Homebox, tagID, tagName)
				if err != nil {
					return nil, err
				}
				sub, err := homebox.DiscoverDescendants(ctx, env.Homebox, rootID, env.Config.MaxBulkActionItems)
				if err != nil {
					return nil, err
				}

				results := make([]bulkItemResult, 0, len(sub.Items))
				for _, item := range sub.Items {
					if item.ID == "" {
						continue
					}
					name := ""
					if item.Name != nil {
						name = *item.Name
					}
					currentTagIDs := make([]string, 0, len(item.Tags)+1)
					hasTag := false
					for _, t := range item.Tags {
						currentTagIDs = append(currentTagIDs, t.ID)
						if t.ID == resolvedTagID {
							hasTag = true
						}
					}
					if hasTag {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "already-tagged"})
						continue
					}
					if dryRun {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "would-tag"})
						continue
					}
					newTagIDs := append(currentTagIDs, resolvedTagID)
					if _, err := env.Homebox.Patch(ctx, "/v1/entities/"+item.ID, map[string]any{"tagIds": newTagIDs}, nil); err != nil {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "failed", Error: err.Error()})
					} else {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "tagged"})
					}
				}

				return map[string]any{
					"tagId":         resolvedTagID,
					"affectedCount": len(sub.Items),
					"truncated":     sub.Truncated,
					"dryRun":        dryRun,
					"results":       results,
				}, nil
			},
		},
		{
			Name:        "actions_attach_photo_by_tag",
			Description: fmt.Sprintf("Bulk action: upload the same photo to every item carrying a given tag. Skips items that already have a photo attachment unless force is set. Pass tagId for an existing tag (from tags_list), or tagName to find it by name. Capped at %d items (MAX_BULK_ACTION_ITEMS); the result's truncated field is true if more items carry the tag than that.", maxItems),
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"tagId":      propSafeID("Existing tag UUID"),
				"tagName":    map[string]any{"type": "string", "minLength": 1, "maxLength": 255, "description": "Tag name, used when tagId is not supplied"},
				"fileBase64": propStr("Base64-encoded image content"),
				"fileName":   propStr("File name including extension"),
				"force":      propBool("Upload even to items that already have a photo attachment"),
			}, "fileBase64", "fileName"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				tagID, err := optionalSafeID(args, "tagId")
				if err != nil {
					return nil, err
				}
				tagName, _ := getString(args, "tagName")
				fileBase64, _ := getString(args, "fileBase64")
				fileName, _ := getString(args, "fileName")
				force, _ := getBool(args, "force")

				fileBytes, err := base64.StdEncoding.DecodeString(fileBase64)
				if err != nil {
					return nil, fmt.Errorf("invalid base64 fileBase64: %w", err)
				}

				resolvedTagID, err := homebox.ResolveTagID(ctx, env.Homebox, tagID, tagName)
				if err != nil {
					return nil, err
				}
				var tag struct {
					Items []homebox.EntityOut `json:"items"`
				}
				if err := env.Homebox.GetJSON(ctx, "/v1/tags/"+resolvedTagID, nil, &tag); err != nil {
					return nil, err
				}

				var allItems []homebox.EntityOut
				for _, e := range tag.Items {
					if e.EntityType == nil || !e.EntityType.IsLocation {
						allItems = append(allItems, e)
					}
				}
				truncated := len(allItems) > env.Config.MaxBulkActionItems
				items := allItems
				if truncated {
					items = allItems[:env.Config.MaxBulkActionItems]
				}

				results := make([]bulkItemResult, 0, len(items))
				for _, item := range items {
					if item.ID == "" {
						continue
					}
					name := ""
					if item.Name != nil {
						name = *item.Name
					}
					if !force {
						var full homebox.EntityOut
						if err := env.Homebox.GetJSON(ctx, "/v1/entities/"+item.ID, nil, &full); err != nil {
							results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "failed", Error: err.Error()})
							continue
						}
						hasPhoto := false
						for _, a := range full.Attachments {
							if a.Type == "photo" {
								hasPhoto = true
								break
							}
						}
						if hasPhoto {
							results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "skipped-has-photo"})
							continue
						}
					}
					_, err := env.Homebox.Request(ctx, "POST", "/v1/entities/"+item.ID+"/attachments", homebox.RequestOptions{
						Multipart: map[string]homebox.MultipartPart{
							"file": {FileName: fileName, Data: fileBytes, IsFile: true},
							"name": {Value: fileName},
							"type": {Value: "photo"},
						},
					})
					if err != nil {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "failed", Error: err.Error()})
					} else {
						results = append(results, bulkItemResult{ID: item.ID, Name: name, Status: "uploaded"})
					}
				}

				return map[string]any{
					"tagId":        resolvedTagID,
					"matchedCount": len(items),
					"truncated":    truncated,
					"results":      results,
				}, nil
			},
		},
	}
}
