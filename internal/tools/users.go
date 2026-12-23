package tools

import "context"

func userTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "users_self_get",
			Description: "Get the profile of the currently authenticated Homebox user.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/users/self", nil)
			},
		},
		{
			Name:        "users_self_update",
			Description: "Update the currently authenticated user's name or email.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":  propStr(""),
				"email": propStr(""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Put(ctx, "/v1/users/self", args, nil)
			},
		},
		{
			Name:        "users_self_delete",
			Description: "PERMANENTLY delete the currently authenticated user's account and all their data. Irreversible — only use when explicitly confirmed.",
			Write:       true,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Delete(ctx, "/v1/users/self", nil)
			},
		},
		{
			Name:        "users_change_password",
			Description: "Change the currently authenticated user's password.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"current": propStr(""),
				"new":     propStr(""),
			}, "current", "new"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Put(ctx, "/v1/users/change-password", args, nil)
			},
		},
		{
			Name:        "users_register",
			Description: "Register a new Homebox user account using a group invitation token (see group_invitations_create).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":     propStr(""),
				"email":    propStr(""),
				"password": propStr(""),
				"token":    propStr("Group invitation token"),
			}, "name", "email", "password", "token"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				return env.Homebox.Post(ctx, "/v1/users/register", args, nil)
			},
		},
	}
}
