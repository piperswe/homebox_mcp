package tools

import "context"

func groupTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "group_get",
			Description: "Get the current Homebox group's settings (name, currency, etc).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups", nil)
			},
		},
		{
			Name:        "group_update",
			Description: "Update the current group's name or currency.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"currency": propStr("Currency code, e.g. USD"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Put(ctx, "/v1/groups", args, nil)
			},
		},
		{
			Name:        "group_invitations_create",
			Description: "Create an invitation token so a new user can register into this group.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"uses":      propInt("How many times the invitation can be used", intPtr(1), intPtr(100)),
				"expiresAt": propStr("ISO 8601 expiry date"),
			}, "uses"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/groups/invitations", args, nil)
			},
		},
		{
			Name:        "group_invitations_list",
			Description: "List outstanding group invitations.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/invitations", nil)
			},
		},
		{
			Name:        "group_invitations_delete",
			Description: "Revoke a group invitation.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Invitation UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/groups/invitations/"+id, nil)
			},
		},
		{
			Name:        "group_members_list",
			Description: "List all members of the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/members", nil)
			},
		},
		{
			Name:        "group_members_remove",
			Description: "Remove a user from the group.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"userId": propSafeID("User UUID"),
			}, "userId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				userID, err := requireSafeID(args, "userId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/groups/members/"+userID, nil)
			},
		},
		{
			Name:        "group_statistics",
			Description: "Get high-level inventory statistics for the group (total items, total value, etc).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/statistics", nil)
			},
		},
		{
			Name:        "group_statistics_tags",
			Description: "Get item-count statistics broken down by tag.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/statistics/tags", nil)
			},
		},
		{
			Name:        "group_statistics_locations",
			Description: "Get item-count statistics broken down by location.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/statistics/locations", nil)
			},
		},
		{
			Name:        "group_statistics_purchase_price",
			Description: "Get total purchase price statistics over time.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/groups/statistics/purchase-price", nil)
			},
		},
	}
}
