package tools

import "context"

func notifierTools(env *Env) []ToolDef {
	notifIDDesc := "Homebox notifier UUID"
	return []ToolDef{
		{
			Name:        "notifiers_list",
			Description: "List configured notifiers (e.g. Shoutrrr/Apprise notification URLs for maintenance reminders).",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/notifiers", nil)
			},
		},
		{
			Name:        "notifiers_create",
			Description: "Create a new notifier target.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
				"url":      propStr("Shoutrrr-format notification URL"),
				"isActive": propBool(""),
			}, "name", "url"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/notifiers", args, nil)
			},
		},
		{
			Name:        "notifiers_update",
			Description: "Update a notifier's name, URL, or active state. Omitting url leaves it unchanged. Omitting isActive also leaves it unchanged (this tool looks up the notifier's current active state first, since Homebox's update endpoint otherwise defaults it to false).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID(notifIDDesc),
				"name":     map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
				"url":      propStr("Shoutrrr-format notification URL; omit to leave unchanged"),
				"isActive": propBool(""),
			}, "id", "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				updates := copyWithoutKeys(args, "id")
				body := map[string]any{}
				if _, hasActive := updates["isActive"]; !hasActive {
					var list []struct {
						ID       string `json:"id"`
						IsActive *bool  `json:"isActive"`
					}
					if err := env.Homebox.GetJSON(ctx, "/v1/notifiers", nil, &list); err != nil {
						return nil, err
					}
					for _, n := range list {
						if n.ID == id && n.IsActive != nil {
							body["isActive"] = *n.IsActive
							break
						}
					}
				}
				for k, v := range updates {
					body[k] = v
				}
				return env.Homebox.Put(ctx, "/v1/notifiers/"+id, body, nil)
			},
		},
		{
			Name:        "notifiers_delete",
			Description: "Delete a notifier.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(notifIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/notifiers/"+id, nil)
			},
		},
		{
			Name:        "notifiers_test",
			Description: "Send a test notification through a Shoutrrr URL to verify it works.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"url": propStr("")}, "url"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				u, _ := getString(args, "url")
				return env.Homebox.Post(ctx, "/v1/notifiers/test", map[string]string{"url": u}, nil)
			},
		},
	}
}
