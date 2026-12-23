package tools

import "context"

func tagTools(env *Env) []ToolDef {
	tagIDDesc := "Homebox tag UUID"
	return []ToolDef{
		{
			Name:        "tags_list",
			Description: `List all tags (called "Labels" in older Homebox versions). Use this for semantic tag discovery before items_list: identify tags related to the user's request, even when the wording differs, and pass their IDs to items_list.relatedTagIds.`,
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/tags", nil)
			},
		},
		{
			Name:        "tags_get",
			Description: "Get details of a single tag, including items tagged with it.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(tagIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Get(ctx, "/v1/tags/"+id, nil)
			},
		},
		{
			Name:        "tags_create",
			Description: "Create a new tag.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":        map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
				"description": map[string]any{"type": "string", "maxLength": 1000},
				"color":       propStr("Hex color, e.g. #ff0000"),
				"icon":        propStr(""),
				"parentId":    propSafeID("Parent tag UUID, for nested tags"),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				return env.Homebox.Post(ctx, "/v1/tags", args, nil)
			},
		},
		{
			Name:        "tags_update",
			Description: "Update a tag's name, description, color, icon, or parent. Fetches the current tag first, so any field you omit is left unchanged.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":          propSafeID(tagIDDesc),
				"name":        map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
				"description": map[string]any{"type": "string", "maxLength": 1000},
				"color":       propStr(""),
				"icon":        propStr(""),
				"parentId":    propNullableSafeID(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				var current struct {
					Name        *string `json:"name"`
					Description *string `json:"description"`
					Color       *string `json:"color"`
					Icon        *string `json:"icon"`
					ParentID    *string `json:"parentId"`
				}
				if err := env.Homebox.GetJSON(ctx, "/v1/tags/"+id, nil, &current); err != nil {
					return nil, err
				}
				body := map[string]any{
					"name":        current.Name,
					"description": current.Description,
					"color":       current.Color,
					"icon":        current.Icon,
					"parentId":    current.ParentID,
				}
				for k, v := range copyWithoutKeys(args, "id") {
					body[k] = v
				}
				return env.Homebox.Put(ctx, "/v1/tags/"+id, body, nil)
			},
		},
		{
			Name:        "tags_delete",
			Description: "Delete a tag. It is removed from all items that had it.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(tagIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/tags/"+id, nil)
			},
		},
	}
}
