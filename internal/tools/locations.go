package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

type treeItem struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Type     string     `json:"type,omitempty"`
	Children []treeItem `json:"children,omitempty"`
}

func flattenLocationTree(nodes []treeItem, parentID *string) []map[string]any {
	out := make([]map[string]any, 0)
	for _, node := range nodes {
		var p any
		if parentID != nil {
			p = *parentID
		}
		out = append(out, map[string]any{
			"id":       node.ID,
			"name":     node.Name,
			"parentId": p,
		})
		id := node.ID
		out = append(out, flattenLocationTree(node.Children, &id)...)
	}
	return out
}

func locationTools(env *Env) []ToolDef {
	locIDDesc := "Homebox location UUID"
	return []ToolDef{
		{
			Name:        "locations_list",
			Description: "List all storage locations (flattened from the location tree).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				q := url.Values{}
				q.Set("withItems", "false")
				raw, err := env.Homebox.Get(ctx, "/v1/entities/tree", q)
				if err != nil {
					return nil, err
				}
				var tree []treeItem
				b, _ := json.Marshal(raw)
				if err := json.Unmarshal(b, &tree); err != nil {
					return nil, err
				}
				return flattenLocationTree(tree, nil), nil
			},
		},
		{
			Name:        "locations_tree",
			Description: "Get the full nested tree of locations, optionally including items within them.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"withItems": propBool(""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				q := url.Values{}
				if b, ok := getBool(args, "withItems"); ok {
					if b {
						q.Set("withItems", "true")
					} else {
						q.Set("withItems", "false")
					}
				}
				return env.Homebox.Get(ctx, "/v1/entities/tree", q)
			},
		},
		{
			Name:        "locations_get",
			Description: "Get details of a single location, including its child locations/items and item count.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(locIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return homebox.FetchEntityOfKind(ctx, env.Homebox, id, "location")
			},
		},
		{
			Name:        "locations_create",
			Description: "Create a new storage location, optionally nested under a parent location.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":         map[string]any{"type": "string", "minLength": 1},
				"description":  propStr(""),
				"parentId":     propSafeID("Parent location UUID"),
				"entityTypeId": propSafeID("Custom location-type UUID (see entity_types_list). Omit to use the group's default location type."),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				explicitTypeID, err := optionalSafeID(args, "entityTypeId")
				if err != nil {
					return nil, err
				}
				resolvedTypeID, err := env.EntityTypes.ResolveEntityTypeID(ctx, env.Homebox, "location", explicitTypeID)
				if err != nil {
					return nil, err
				}
				if resolvedTypeID == "" {
					return nil, fmt.Errorf("Could not find a location entity type in this group (see entity_types_list). Pass entityTypeId explicitly.")
				}
				body := copyWithoutKeys(args, "entityTypeId")
				body["entityTypeId"] = resolvedTypeID
				return env.Homebox.Post(ctx, "/v1/entities", body, nil)
			},
		},
		{
			Name:        "locations_update",
			Description: "Update a location's name, description, or parent. Fetches the current location first, so any field you omit (including parent) is left unchanged.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":          propSafeID(locIDDesc),
				"name":        propStr(""),
				"description": propStr(""),
				"parentId":    propNullableSafeID("Parent location UUID, or null to un-nest"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				current, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "location")
				if err != nil {
					return nil, err
				}
				body := homebox.EntityUpdateBodyFromCurrent(current)
				for k, v := range copyWithoutKeys(args, "id") {
					body[k] = v
				}
				return env.Homebox.Put(ctx, "/v1/entities/"+id, body, nil)
			},
		},
		{
			Name:        "locations_delete",
			Description: "Delete a location. Items inside it are not deleted but become unassigned.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(locIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				if _, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "location"); err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/entities/"+id, nil)
			},
		},
	}
}
