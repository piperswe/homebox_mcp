package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

func restoreImageMimeType(binary homebox.BinaryResponse, declaredMimeType string) homebox.BinaryResponse {
	if !strings.HasPrefix(binary.MimeType, "image/") && strings.HasPrefix(declaredMimeType, "image/") {
		binary.MimeType = declaredMimeType
	}
	return binary
}

func itemTools(env *Env) []ToolDef {
	itemIDDesc := "Homebox entity (item) UUID"
	return []ToolDef{
		{
			Name:        "items_list",
			Description: `List/search items in the Homebox inventory. Use deepSearch for exhaustive queries over fields that Homebox does not normally index, such as bought-from, amounts, warranty data, and custom fields. Before a normal search, use tags_list to discover inventory-specific tags that may express the user's meaning, then pass their IDs in relatedTagIds (for example, a motorbike request may match a Motorcycle tag). Related tags are searched independently from item text so tagged items are not missed. tagNames is also available when only names are known. Include translations, singular/plural forms, synonyms, abbreviations, and alternate names in alternateNames. The tool combines all unique results. The tags parameter is a strict filter rather than an additional discovery search. Supports filtering by parent item/location ID (there's no direct "only show items in location X" filter — use parentIds with that location's ID, or items_get/locations_get to see an entity's direct children). Homebox's search endpoint returns items and locations/containers mixed together (there's no server-side type filter); this tool drops results that are themselves locations, so a page may come back with fewer than pageSize items per search variation — use locations_list/locations_tree to browse locations specifically.`,
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"q":              propStr("The user's original free-text search string"),
				"alternateNames": propStrArray("English/Spanish translations, singular/plural forms, synonyms, abbreviations, and other names for q", 12),
				"tagNames":       propStrArray("Relevant tag names discovered with tags_list; these are searched in addition to q", 12),
				"relatedTagIds":  propStrArray("Relevant tag IDs discovered with tags_list; searched independently in addition to q", 12),
				"page":           propInt("", intPtr(1), nil),
				"pageSize":       propInt("", intPtr(1), intPtr(200)),
				"tags":           propStrArray("Filter by tag IDs", 0),
				"parentIds":      propStrArray("Filter by parent item/location IDs", 0),
				"deepSearch": map[string]any{
					"type":        "object",
					"description": "Opt-in exhaustive search across complete item details, including purchase/sale amounts, bought-from, warranty, and custom fields. This fetches every matching inventory item's details and can be slow.",
					"properties": map[string]any{
						"q": propStr("Text to find in any scalar item or custom-field value"),
						"filters": map[string]any{
							"type":     "array",
							"maxItems": 20,
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"field":    propStr("Top-level field, dotted path, or custom-field name (for example purchaseFrom)"),
									"operator": propEnum([]string{"contains", "equals", "gt", "gte", "lt", "lte"}, ""),
									"value":    map[string]any{"description": "String, number, or boolean value"},
								},
								"required": []string{"field", "operator", "value"},
							},
						},
						"match":           propEnum([]string{"all", "any"}, "How to combine filters; defaults to all"),
						"includeArchived": propBool("Include archived items in the exhaustive scan"),
					},
				},
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				qStr, _ := getString(args, "q")
				alternateNames := getStringSlice(args, "alternateNames")
				tagNames := getStringSlice(args, "tagNames")
				relatedTagIDs := getStringSlice(args, "relatedTagIds")
				for _, tid := range relatedTagIDs {
					if err := ValidateSafeID("relatedTagIds", tid); err != nil {
						return nil, err
					}
				}
				tags := getStringSlice(args, "tags")
				parentIDs := getStringSlice(args, "parentIds")
				page, hasPage := getInt(args, "page")
				pageSize, hasPageSize := getInt(args, "pageSize")

				if rawDS, ok := args["deepSearch"].(map[string]any); ok && rawDS != nil {
					var opts homebox.DeepSearchOptions
					b, _ := json.Marshal(rawDS)
					if err := json.Unmarshal(b, &opts); err != nil {
						return nil, fmt.Errorf("invalid deepSearch: %w", err)
					}
					if opts.Q == "" && len(opts.Filters) == 0 {
						return nil, fmt.Errorf("deepSearch requires q or at least one filter")
					}
					if !hasPage {
						page = 1
					}
					if !hasPageSize {
						pageSize = 50
					}
					candFilters := url.Values{}
					for _, tid := range tags {
						candFilters.Add("tags", tid)
					}
					for _, pid := range parentIDs {
						candFilters.Add("parentIds", pid)
					}
					return homebox.DeepSearchItems(ctx, env.Homebox, candFilters, opts, page, pageSize)
				}

				baseQuery := url.Values{}
				if hasPage {
					baseQuery.Set("page", strconv.Itoa(page))
				}
				if hasPageSize {
					baseQuery.Set("pageSize", strconv.Itoa(pageSize))
				}
				for _, tid := range tags {
					baseQuery.Add("tags", tid)
				}
				for _, pid := range parentIDs {
					baseQuery.Add("parentIds", pid)
				}

				var searchTerms []string
				if qStr != "" {
					searchTerms = homebox.BuildSearchTerms(qStr, alternateNames)
				}

				relevantTags := make([]homebox.SearchTag, 0)
				if (len(tagNames) > 0 || (len(relatedTagIDs) == 0 && len(searchTerms) > 0)) && len(tags) == 0 {
					var tagCandidates []string
					if len(relatedTagIDs) > 0 {
						tagCandidates = tagNames
					} else {
						tagCandidates = append(append([]string(nil), searchTerms...), tagNames...)
					}
					tagsResp, err := env.Homebox.Get(ctx, "/v1/tags", nil)
					if err != nil {
						return nil, err
					}
					relevantTags = homebox.FindRelevantTags(tagsResp, tagCandidates)
				}

				searchedTagIDs := make([]string, 0)
				if len(tags) == 0 {
					seen := make(map[string]bool)
					for _, tid := range relatedTagIDs {
						if !seen[tid] {
							seen[tid] = true
							searchedTagIDs = append(searchedTagIDs, tid)
						}
					}
					for _, rt := range relevantTags {
						if !seen[rt.ID] {
							seen[rt.ID] = true
							searchedTagIDs = append(searchedTagIDs, rt.ID)
						}
					}
				}

				type searchJob struct {
					query url.Values
				}
				var jobs []searchJob
				for _, term := range searchTerms {
					jq := cloneValues(baseQuery)
					jq.Set("q", term)
					jobs = append(jobs, searchJob{query: jq})
				}
				for _, tid := range searchedTagIDs {
					jq := cloneValues(baseQuery)
					jq.Del("q")
					jq.Del("tags")
					jq.Add("tags", tid)
					jobs = append(jobs, searchJob{query: jq})
				}
				if len(jobs) == 0 {
					jobs = append(jobs, searchJob{query: cloneValues(baseQuery)})
				}

				results := make([]map[string]any, len(jobs))
				var wg sync.WaitGroup
				var firstErr error
				var errMu sync.Mutex
				for i, job := range jobs {
					wg.Add(1)
					go func(idx int, q url.Values) {
						defer wg.Done()
						raw, err := env.Homebox.Get(ctx, "/v1/entities", q)
						if err != nil {
							errMu.Lock()
							if firstErr == nil {
								firstErr = err
							}
							errMu.Unlock()
							return
						}
						if m, ok := raw.(map[string]any); ok {
							results[idx] = m
						}
					}(i, job.query)
				}
				wg.Wait()
				if firstErr != nil {
					return nil, firstErr
				}

				merged := homebox.MergeEntitySearchResults(results, searchTerms)
				merged["matchedTags"] = relevantTags
				merged["searchedTagIds"] = searchedTagIDs

				rawItems, _ := merged["items"].([]any)
				filtered := make([]any, 0, len(rawItems))
				for _, ri := range rawItems {
					if m, ok := ri.(map[string]any); ok {
						if et, ok := m["entityType"].(map[string]any); ok {
							if isLoc, _ := et["isLocation"].(bool); isLoc {
								continue
							}
						}
					}
					filtered = append(filtered, ri)
				}
				merged["items"] = filtered
				return merged, nil
			},
		},
		{
			Name:        "items_get",
			Description: "Get full details of a single item by ID. Optionally include its photos, documents, or all attachment contents directly in the MCP response.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id":                 propSafeID(itemIDDesc),
				"includeAttachments": propEnum([]string{"photos", "documents", "all"}, "Also return matching attachment contents; omit to return item details and attachment metadata only"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				includeAtt, _ := getString(args, "includeAttachments")
				item, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "item")
				if err != nil {
					return nil, err
				}
				if includeAtt == "" {
					return item, nil
				}
				var wanted []homebox.AttachmentMeta
				for _, a := range item.Attachments {
					isPhoto := a.Type == "photo" || strings.HasPrefix(a.MimeType, "image/")
					if includeAtt == "photos" && !isPhoto {
						continue
					}
					if includeAtt == "documents" && isPhoto {
						continue
					}
					wanted = append(wanted, a)
				}
				binaries := make([]homebox.BinaryResponse, len(wanted))
				var wg sync.WaitGroup
				var firstErr error
				var errMu sync.Mutex
				for i, a := range wanted {
					wg.Add(1)
					go func(idx int, att homebox.AttachmentMeta) {
						defer wg.Done()
						raw, err := env.Homebox.Request(ctx, "GET", fmt.Sprintf("/v1/entities/%s/attachments/%s", id, att.ID), homebox.RequestOptions{Binary: true})
						if err != nil {
							errMu.Lock()
							if firstErr == nil {
								firstErr = err
							}
							errMu.Unlock()
							return
						}
						bin := raw.(homebox.BinaryResponse)
						binaries[idx] = restoreImageMimeType(bin, att.MimeType)
					}(i, a)
				}
				wg.Wait()
				if firstErr != nil {
					return nil, firstErr
				}
				return ToolContentResult{
					Kind:     "tool-content",
					Value:    item,
					Binaries: binaries,
				}, nil
			},
		},
		{
			Name:        "items_photo_get",
			Description: "Return an item's primary photo as native MCP image content (or its first photo when no primary is set). Use this after items_list whenever the user asks to see, show, or send a photo. The tool result itself delivers the image: after calling it, do not create or write a Markdown ![...](attachment:...) reference, because that reference is not portable to chat bridges such as Telegram.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(itemIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				var item homebox.EntityOut
				if err := env.Homebox.GetJSON(ctx, "/v1/entities/"+id, nil, &item); err != nil {
					return nil, err
				}
				var photos []homebox.AttachmentMeta
				for _, a := range item.Attachments {
					if a.Type == "photo" || strings.HasPrefix(a.MimeType, "image/") {
						photos = append(photos, a)
					}
				}
				if len(photos) == 0 {
					return nil, fmt.Errorf("Item %s has no photo attachments", id)
				}
				photo := photos[0]
				for _, p := range photos {
					if p.Primary {
						photo = p
						break
					}
				}
				raw, err := env.Homebox.Request(ctx, "GET", fmt.Sprintf("/v1/entities/%s/attachments/%s", id, photo.ID), homebox.RequestOptions{Binary: true})
				if err != nil {
					return nil, err
				}
				image := restoreImageMimeType(raw.(homebox.BinaryResponse), photo.MimeType)
				return ToolContentResult{
					Kind: "tool-content",
					Value: map[string]any{
						"itemId":       id,
						"attachmentId": photo.ID,
						"delivery":     "The photo is included as native image content in this tool result. Do not emit an attachment: Markdown link; acknowledge briefly without reproducing the image URL.",
					},
					Binaries: []homebox.BinaryResponse{image},
				}, nil
			},
		},
		{
			Name:        "items_path",
			Description: "Get the breadcrumb path (ancestor locations) of an item.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(itemIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Get(ctx, "/v1/entities/"+id+"/path", nil)
			},
		},
		{
			Name:        "items_fields",
			Description: "List the distinct custom field names used across all items.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Get(ctx, "/v1/entities/fields", nil)
			},
		},
		{
			Name:        "items_field_values",
			Description: "List the distinct values used for a given custom field name.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{"field": propStr("")}, "field"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				field, _ := getString(args, "field")
				q := url.Values{}
				q.Set("field", field)
				return env.Homebox.Get(ctx, "/v1/entities/fields/values", q)
			},
		},
		{
			Name:        "items_export",
			Description: "Export the full inventory as a CSV string.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Request(ctx, "GET", "/v1/entities/export", homebox.RequestOptions{Raw: true})
			},
		},
		{
			Name:        "items_create",
			Description: "Create a new item in the inventory.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"name":         map[string]any{"type": "string", "minLength": 1, "maxLength": 255},
				"description":  map[string]any{"type": "string", "maxLength": 1000},
				"parentId":     propSafeID("Location or parent item UUID the item lives in"),
				"tagIds":       propStrArray("", 0),
				"quantity":     propNum(""),
				"manufacturer": propStr(""),
				"modelNumber":  propStr(""),
				"entityTypeId": propSafeID("Custom entity-type/template UUID (see entity_types_list). Omit to use the group's default item type."),
			}, "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				explicitTypeID, err := optionalSafeID(args, "entityTypeId")
				if err != nil {
					return nil, err
				}
				resolvedTypeID, err := env.EntityTypes.ResolveEntityTypeID(ctx, env.Homebox, "item", explicitTypeID)
				if err != nil {
					return nil, err
				}
				body := copyWithoutKeys(args, "entityTypeId")
				if resolvedTypeID != "" {
					body["entityTypeId"] = resolvedTypeID
				}
				return env.Homebox.Post(ctx, "/v1/entities", body, nil)
			},
		},
		{
			Name:        "items_update",
			Description: "Update an item's details (name, description, tags, purchase/warranty/sale info, custom fields, etc). Fetches the current item first, so any field you omit is left unchanged. To move an item, change its parentId.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":               propSafeID(itemIDDesc),
				"name":             propStr(""),
				"description":      propStr(""),
				"quantity":         propNum(""),
				"parentId":         propNullableSafeID("Location or parent item UUID, or null to un-nest"),
				"tagIds":           propStrArray("", 0),
				"entityTypeId":     propSafeID(""),
				"archived":         propBool(""),
				"insured":          propBool(""),
				"assetId":          propStr(""),
				"manufacturer":     propStr(""),
				"modelNumber":      propStr(""),
				"serialNumber":     propStr(""),
				"notes":            propStr(""),
				"purchaseFrom":     propStr(""),
				"purchasePrice":    propNum(""),
				"purchaseDate":     propStr("ISO 8601 date"),
				"soldTo":           propStr(""),
				"soldPrice":        propNum(""),
				"soldDate":         propStr("ISO 8601 date"),
				"soldNotes":        propStr(""),
				"lifetimeWarranty": propBool(""),
				"warrantyExpires":  propStr("ISO 8601 date"),
				"warrantyDetails":  propStr(""),
				"fields": map[string]any{
					"type":        "array",
					"description": "Custom fields for the item",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":           propStr(""),
							"name":         propStr(""),
							"type":         propStr(""),
							"textValue":    propStr(""),
							"numberValue":  propNum(""),
							"booleanValue": propBool(""),
						},
						"required": []string{"name"},
					},
				},
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				if _, err := optionalSafeID(args, "entityTypeId"); err != nil {
					return nil, err
				}
				current, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "item")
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
			Name:        "items_patch",
			Description: "Partially update an item: quantity, tags, parent, or entity type.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID(itemIDDesc),
				"quantity":     propNum(""),
				"tagIds":       propStrArray("", 0),
				"parentId":     propNullableSafeID(""),
				"entityTypeId": propSafeID(""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				if _, err := optionalSafeID(args, "parentId"); err != nil {
					return nil, err
				}
				if _, err := optionalSafeID(args, "entityTypeId"); err != nil {
					return nil, err
				}
				if _, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "item"); err != nil {
					return nil, err
				}
				return env.Homebox.Patch(ctx, "/v1/entities/"+id, copyWithoutKeys(args, "id"), nil)
			},
		},
		{
			Name:        "items_delete",
			Description: "Permanently delete an item.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"id": propSafeID(itemIDDesc)}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				if _, err := homebox.FetchEntityOfKind(ctx, env.Homebox, id, "item"); err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/entities/"+id, nil)
			},
		},
		{
			Name:        "items_import",
			Description: "Bulk-import items from a Homebox-format CSV string.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{"csv": propStr("CSV file content")}, "csv"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				csvStr, _ := getString(args, "csv")
				return env.Homebox.Request(ctx, "POST", "/v1/entities/import", homebox.RequestOptions{
					Multipart: map[string]homebox.MultipartPart{
						"csv": {FileName: "import.csv", Data: []byte(csvStr), IsFile: true},
					},
				})
			},
		},
		{
			Name:        "items_attachment_add",
			Description: "Attach a file (photo, manual, warranty, receipt, or other) to an item.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":         propSafeID(itemIDDesc),
				"fileBase64": propStr("Base64-encoded file content"),
				"fileName":   propStr("File name including extension"),
				"type":       propEnum([]string{"photo", "manual", "warranty", "attachment", "receipt"}, "Attachment type"),
				"primary":    propBool("Set as the item's primary photo"),
			}, "id", "fileBase64", "fileName", "type"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				fileBase64, _ := getString(args, "fileBase64")
				fileName, _ := getString(args, "fileName")
				attType, _ := getString(args, "type")
				data, err := base64.StdEncoding.DecodeString(fileBase64)
				if err != nil {
					return nil, fmt.Errorf("invalid base64 fileBase64: %w", err)
				}
				parts := map[string]homebox.MultipartPart{
					"file": {FileName: fileName, Data: data, IsFile: true},
					"name": {Value: fileName},
					"type": {Value: attType},
				}
				if primary, ok := getBool(args, "primary"); ok {
					parts["primary"] = homebox.MultipartPart{Value: strconv.FormatBool(primary)}
				}
				return env.Homebox.Request(ctx, "POST", "/v1/entities/"+id+"/attachments", homebox.RequestOptions{
					Multipart: parts,
				})
			},
		},
		{
			Name:        "items_attachment_add_external",
			Description: "Link an item to a document or URL in an external system, without uploading the file itself.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":             propSafeID(itemIDDesc),
				"externalId":     propStr("ID/URL of the external document"),
				"sourceType":     propStr(`What kind of external system this is, e.g. "url"`),
				"attachmentType": propEnum([]string{"photo", "manual", "warranty", "attachment", "receipt"}, "Attachment type"),
				"title":          propStr(""),
			}, "id", "externalId", "sourceType", "attachmentType"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				externalID, _ := getString(args, "externalId")
				sourceType, _ := getString(args, "sourceType")
				attachmentType, _ := getString(args, "attachmentType")
				body := map[string]any{
					"external_id":     externalID,
					"source_type":     sourceType,
					"attachment_type": attachmentType,
				}
				if title, ok := getString(args, "title"); ok {
					body["title"] = title
				}
				return env.Homebox.Post(ctx, "/v1/entities/"+id+"/attachments/external", body, nil)
			},
		},
		{
			Name:        "items_attachment_get",
			Description: "Return an item's attachment contents. Photos are returned as MCP image content; manuals, receipts, warranties, and other documents are returned as embedded MCP resources.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID(itemIDDesc),
				"attachmentId": propSafeID(""),
			}, "id", "attachmentId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				attID, err := requireSafeID(args, "attachmentId")
				if err != nil {
					return nil, err
				}
				var item homebox.EntityOut
				if err := env.Homebox.GetJSON(ctx, "/v1/entities/"+id, nil, &item); err != nil {
					return nil, err
				}
				declaredMime := ""
				for _, a := range item.Attachments {
					if a.ID == attID {
						declaredMime = a.MimeType
						break
					}
				}
				raw, err := env.Homebox.Request(ctx, "GET", fmt.Sprintf("/v1/entities/%s/attachments/%s", id, attID), homebox.RequestOptions{Binary: true})
				if err != nil {
					return nil, err
				}
				return restoreImageMimeType(raw.(homebox.BinaryResponse), declaredMime), nil
			},
		},
		{
			Name:        "items_attachment_update",
			Description: "Update an attachment's title, type, or whether it is the item's primary photo.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID(itemIDDesc),
				"attachmentId": propSafeID(""),
				"title":        propStr(""),
				"type":         propStr(""),
				"primary":      propBool(""),
			}, "id", "attachmentId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				attID, err := requireSafeID(args, "attachmentId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Put(ctx, fmt.Sprintf("/v1/entities/%s/attachments/%s", id, attID), copyWithoutKeys(args, "id", "attachmentId"), nil)
			},
		},
		{
			Name:        "items_attachment_delete",
			Description: "Delete an attachment from an item.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":           propSafeID(itemIDDesc),
				"attachmentId": propSafeID(""),
			}, "id", "attachmentId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				attID, err := requireSafeID(args, "attachmentId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, fmt.Sprintf("/v1/entities/%s/attachments/%s", id, attID), nil)
			},
		},
		{
			Name:        "items_maintenance_list",
			Description: "List maintenance log entries for an item.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"id":     propSafeID(itemIDDesc),
				"status": propEnum([]string{"scheduled", "completed", "both"}, ""),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				q := url.Values{}
				if status, ok := getString(args, "status"); ok && status != "" {
					q.Set("status", status)
				}
				return env.Homebox.Get(ctx, "/v1/entities/"+id+"/maintenance", q)
			},
		},
		{
			Name:        "maintenance_list_all",
			Description: "List maintenance log entries across every item in the inventory.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"status": propEnum([]string{"scheduled", "completed", "both"}, ""),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				q := url.Values{}
				if status, ok := getString(args, "status"); ok && status != "" {
					q.Set("status", status)
				}
				return env.Homebox.Get(ctx, "/v1/maintenance", q)
			},
		},
		{
			Name:        "items_maintenance_create",
			Description: "Add a maintenance log entry to an item.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"id":            propSafeID(itemIDDesc),
				"name":          map[string]any{"type": "string", "minLength": 1},
				"description":   propStr(""),
				"cost":          propStr(`Decimal amount as a string, e.g. "25.00"`),
				"scheduledDate": propStr("ISO 8601 date"),
				"completedDate": propStr("ISO 8601 date"),
			}, "id", "name"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				id, err := requireSafeID(args, "id")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Post(ctx, "/v1/entities/"+id+"/maintenance", copyWithoutKeys(args, "id"), nil)
			},
		},
		{
			Name:        "items_maintenance_update",
			Description: "Update a maintenance log entry (e.g. mark it completed).",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"entryId":       propSafeID("Maintenance entry UUID"),
				"name":          propStr(""),
				"description":   propStr(""),
				"cost":          propStr(""),
				"scheduledDate": propStr(""),
				"completedDate": propStr(""),
			}, "entryId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				entryID, err := requireSafeID(args, "entryId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Put(ctx, "/v1/maintenance/"+entryID, copyWithoutKeys(args, "entryId"), nil)
			},
		},
		{
			Name:        "items_maintenance_delete",
			Description: "Delete a maintenance log entry.",
			Write:       true,
			InputSchema: schemaObj(map[string]any{
				"entryId": propSafeID("Maintenance entry UUID"),
			}, "entryId"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				entryID, err := requireSafeID(args, "entryId")
				if err != nil {
					return nil, err
				}
				return env.Homebox.Delete(ctx, "/v1/maintenance/"+entryID, nil)
			},
		},
	}
}

func cloneValues(in url.Values) url.Values {
	out := make(url.Values, len(in))
	for k, v := range in {
		out[k] = append([]string(nil), v...)
	}
	return out
}
