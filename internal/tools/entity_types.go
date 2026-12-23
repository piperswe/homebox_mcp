package tools

import "context"

func entityTypeTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "entity_types_list",
			Description: `List the entity types (templates) this Homebox group has — the built-in "Location" and "Item" types plus any custom ones. Each has an isLocation flag. Useful for entityTypeId when creating an item/location of a custom type.`,
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.EntityTypes.ListEntityTypes(ctx, env.Homebox)
			},
		},
	}
}
