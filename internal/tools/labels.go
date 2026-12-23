package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

func labelTools(env *Env) []ToolDef {
	maxLabels := env.Config.MaxBulkActionItems
	return []ToolDef{
		{
			Name:        "labels_generate_qr_sheet",
			Description: fmt.Sprintf(`Generate a printable A4 PDF of QR-code labels in the original label-sheet layout: 5 per row in 40 mm cells, each a QR code linking to the entity's Homebox web page with "🛠️ luisriverag" (LABEL_BRANDING_TEXT) under it. Use this whenever the user asks for the QR code or QR label of anything in Homebox -- one item (a single id in itemIds) or many at once -- rather than qrcode_generate, which only returns a bare image. Combine any of: itemIds and locationIds (labels for those entities themselves), itemsInLocationIds (every item inside those locations, including inside nested containers), tagIds/tagNames (every item carrying those tags), and raw urls. Look ids up first (items_list, locations_list, tags_list). Duplicates are printed once; at most %d labels (MAX_BULK_ACTION_ITEMS). Labels never show item names, only the QR and the branding. Returns the PDF as native MCP document content alongside a JSON summary.`, maxLabels),
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"itemIds":            propStrArray("Item UUIDs to include", 500),
				"locationIds":        propStrArray("Location UUIDs to label (the location itself)", 500),
				"itemsInLocationIds": propStrArray("Location (or container item) UUIDs whose contents to label, including nested items", 50),
				"tagIds":             propStrArray("Tag UUIDs: label every item carrying any of them", 50),
				"tagNames":           propStrArray("Tag names (case-insensitive), used like tagIds; unknown names are reported, never created", 50),
				"urls":               propStrArray("Raw Homebox web-UI URLs to include directly", 500),
				"cols":               propInt("Labels per row on the page. Default 5 (the original 40 mm cells).", intPtr(1), intPtr(10)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				itemIDs := getStringSlice(args, "itemIds")
				locationIDs := getStringSlice(args, "locationIds")
				itemsInLocIDs := getStringSlice(args, "itemsInLocationIds")
				tagIDs := getStringSlice(args, "tagIds")
				tagNames := getStringSlice(args, "tagNames")
				urls := getStringSlice(args, "urls")
				cols := 5
				if v, ok := getInt(args, "cols"); ok && v >= 1 && v <= 10 {
					cols = v
				}

				for _, group := range []struct {
					name string
					ids  []string
				}{
					{"itemIds", itemIDs},
					{"locationIds", locationIDs},
					{"itemsInLocationIds", itemsInLocIDs},
					{"tagIds", tagIDs},
				} {
					for _, id := range group.ids {
						if err := ValidateSafeID(group.name, id); err != nil {
							return nil, err
						}
					}
				}

				directIDs := append(append([]string(nil), itemIDs...), locationIDs...)
				resolved, err := homebox.ResolveEntityLabelEntries(ctx, env.Homebox, env.Config.Homebox.WebURL, directIDs)
				if err != nil {
					return nil, err
				}

				collected := append([]homebox.LabelEntry(nil), resolved.Entries...)
				fromLocations := make(map[string]int)
				fromTags := make(map[string]int)
				truncated := false

				for _, locID := range itemsInLocIDs {
					sub, err := homebox.DiscoverDescendants(ctx, env.Homebox, locID, maxLabels)
					if err != nil {
						return nil, err
					}
					count := 0
					for _, item := range sub.Items {
						if item.ID == locID {
							continue
						}
						collected = append(collected, homebox.EntityLabelEntry(env.Config.Homebox.WebURL, &item))
						count++
					}
					fromLocations[locID] = count
					if sub.Truncated {
						truncated = true
					}
				}

				var namedTagIDs, unknownTagNames []string
				if len(tagNames) > 0 {
					namedTagIDs, unknownTagNames, err = homebox.FindTagIdsByName(ctx, env.Homebox, tagNames)
					if err != nil {
						return nil, err
					}
				}

				seenTagIDs := make(map[string]bool)
				for _, tid := range append(append([]string(nil), tagIDs...), namedTagIDs...) {
					if seenTagIDs[tid] {
						continue
					}
					seenTagIDs[tid] = true
					items, cut, err := homebox.ItemsWithTag(ctx, env.Homebox, tid, maxLabels)
					if err != nil {
						return nil, err
					}
					fromTags[tid] = len(items)
					for i := range items {
						collected = append(collected, homebox.EntityLabelEntry(env.Config.Homebox.WebURL, &items[i]))
					}
					if cut {
						truncated = true
					}
				}

				collected = append(collected, homebox.URLLabelEntries(urls)...)

				seenURLs := make(map[string]bool)
				entries := make([]homebox.LabelEntry, 0, len(collected))
				for _, e := range collected {
					if !seenURLs[e.URL] {
						seenURLs[e.URL] = true
						entries = append(entries, e)
					}
				}
				if len(entries) > maxLabels {
					entries = entries[:maxLabels]
					truncated = true
				}
				if len(entries) == 0 {
					var reasons []string
					if len(resolved.NotFound) > 0 {
						reasons = append(reasons, "ids not found: "+strings.Join(resolved.NotFound, ", "))
					}
					if len(unknownTagNames) > 0 {
						reasons = append(reasons, "unknown tags: "+strings.Join(unknownTagNames, ", "))
					}
					if len(itemsInLocIDs) > 0 || len(tagIDs) > 0 || len(tagNames) > 0 {
						reasons = append(reasons, "the given locations/tags contain no items")
					}
					if len(reasons) > 0 {
						return nil, fmt.Errorf("Nothing to label (%s).", strings.Join(reasons, "; "))
					}
					return nil, fmt.Errorf("Provide at least one of itemIds, locationIds, itemsInLocationIds, tagIds, tagNames, or urls.")
				}

				pdfBytes, err := homebox.GenerateLabelSheetPDF(entries, cols, env.Config.LabelBrandingText)
				if err != nil {
					return nil, err
				}

				summary := map[string]any{
					"labelCount": len(entries),
					"cols":       cols,
					"sizeBytes":  len(pdfBytes),
				}
				if len(fromLocations) > 0 {
					summary["itemsFromLocations"] = fromLocations
				}
				if len(fromTags) > 0 {
					summary["itemsFromTags"] = fromTags
				}
				if len(resolved.NotFound) > 0 {
					summary["skippedNotFound"] = resolved.NotFound
				}
				if len(unknownTagNames) > 0 {
					summary["unknownTagNames"] = unknownTagNames
				}
				if truncated {
					summary["truncated"] = true
					summary["maxLabels"] = maxLabels
				}

				return ToolContentResult{
					Kind:  "tool-content",
					Value: summary,
					Binaries: []homebox.BinaryResponse{
						{
							Kind:     "binary",
							Data:     base64.StdEncoding.EncodeToString(pdfBytes),
							MimeType: "application/pdf",
							URI:      "homebox-mcp://labels/" + homebox.LabelSheetFilename(entries),
						},
					},
				}, nil
			},
		},
	}
}
