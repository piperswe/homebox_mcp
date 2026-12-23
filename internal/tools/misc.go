package tools

import (
	"context"
	"net/url"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

func miscTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "status_get",
			Description: "Get the Homebox server status/version/health info.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/status", nil)
			},
		},
		{
			Name:        "currency_list",
			Description: "List the currencies Homebox supports.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/currencies", nil)
			},
		},
		{
			Name:        "assets_get_by_id",
			Description: "Look up an item by its short numeric asset ID (as printed on asset labels/QR codes).",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"assetId": propSafeID(`Asset ID, e.g. "000-001"`),
			}, "assetId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				assetID, err := requireSafeID(args, "assetId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Get(ctx, "/v1/assets/"+assetID, nil)
			},
		},
		{
			Name:        "qrcode_generate",
			Description: "Generate a bare QR code image encoding arbitrary data. Returns native MCP image content. For an item's or location's QR code or printable label, use labels_generate_qr_sheet instead: it returns the labelled PDF.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"data": propStr("Data to encode, e.g. a Homebox item URL"),
			}, "data"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				data, _ := getString(args, "data")
				q := url.Values{}
				q.Set("data", data)
				return env.Homebox.Request(ctx, "GET", "/v1/qrcode", homebox.RequestOptions{
					Query:  q,
					Binary: true,
				})
			},
		},
	}
}
