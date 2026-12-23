package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/piperswe/homebox_mcp/internal/homebox"
)

func spendSummaryToCSV(summary *homebox.SpendSummary) string {
	lines := []string{"dimension,key,total,count"}
	dims := []struct {
		name    string
		buckets []homebox.SpendBucket
	}{
		{"vendor", summary.ByVendor},
		{"location", summary.ByLocation},
		{"tag", summary.ByTag},
		{"month", summary.ByMonth},
	}
	for _, d := range dims {
		for _, b := range d.buckets {
			escaped := strings.ReplaceAll(b.Label, `"`, `""`)
			lines = append(lines, fmt.Sprintf(`%s,"%s",%v,%d`, d.name, escaped, b.Total, b.Count))
		}
	}
	return strings.Join(lines, "\n")
}

func reportingTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "reporting_bill_of_materials",
			Description: "Export a full bill-of-materials report of the inventory as a CSV string.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				return env.Homebox.Request(ctx, "GET", "/v1/reporting/bill-of-materials", homebox.RequestOptions{Raw: true})
			},
		},
		{
			Name:        "reporting_spend_summary",
			Description: "Analyze purchase spending across the inventory: totals by vendor, location, and tag (equal-split across an item's tags, so a multi-tag item doesn't inflate every one of its tags' totals), plus spend over time by month. Purchase price/date/vendor aren't on the item list endpoint, so this fetches every candidate item's full details -- can be slow on a large inventory; narrow scope with locationIds/tagIds when possible (startDate/endDate can only filter afterward, once purchaseDate is known). Returns structured JSON and a CSV string; unless charts=false, also renders bar charts (vendor/location/tag) and a line chart (spend over time) as native MCP image content.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"startDate":   propStr("ISO date (YYYY-MM-DD), inclusive lower bound on purchaseDate"),
				"endDate":     propStr("ISO date (YYYY-MM-DD), inclusive upper bound on purchaseDate"),
				"locationIds": propStrArray("Restrict to items directly under these location IDs", 0),
				"tagIds":      propStrArray("Restrict to items carrying any of these tag IDs", 0),
				"topN":        propInt("Top N vendors/locations/tags to include. Default 20.", intPtr(1), intPtr(50)),
				"charts":      propBool("Also render PNG bar/line chart images. Default true."),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				startDate, _ := getString(args, "startDate")
				endDate, _ := getString(args, "endDate")
				locIDs := getStringSlice(args, "locationIds")
				for _, lid := range locIDs {
					if err := ValidateSafeID("locationIds", lid); err != nil {
						return nil, err
					}
				}
				tagIDs := getStringSlice(args, "tagIds")
				for _, tid := range tagIDs {
					if err := ValidateSafeID("tagIds", tid); err != nil {
						return nil, err
					}
				}
				topN := 20
				if v, ok := getInt(args, "topN"); ok && v >= 1 && v <= 50 {
					topN = v
				}
				charts := true
				if v, ok := getBool(args, "charts"); ok {
					charts = v
				}

				summary, err := homebox.ComputeSpendSummary(ctx, env.Homebox, homebox.SpendFilters{
					StartDate:   startDate,
					EndDate:     endDate,
					LocationIDs: locIDs,
					TagIDs:      tagIDs,
				}, topN)
				if err != nil {
					return nil, err
				}

				value := map[string]any{
					"scanned":    summary.Scanned,
					"matched":    summary.Matched,
					"totalSpend": summary.TotalSpend,
					"byVendor":   summary.ByVendor,
					"byLocation": summary.ByLocation,
					"byTag":      summary.ByTag,
					"byMonth":    summary.ByMonth,
					"csv":        spendSummaryToCSV(summary),
				}
				if !charts {
					return value, nil
				}

				type chartJob struct {
					name   string
					render func() ([]byte, error)
				}
				var jobs []chartJob
				if len(summary.ByVendor) > 0 {
					jobs = append(jobs, chartJob{"spend-by-vendor", func() ([]byte, error) {
						return homebox.RenderBarChartPNG("Spend by vendor", summary.ByVendor)
					}})
				}
				if len(summary.ByLocation) > 0 {
					jobs = append(jobs, chartJob{"spend-by-location", func() ([]byte, error) {
						return homebox.RenderBarChartPNG("Spend by location", summary.ByLocation)
					}})
				}
				if len(summary.ByTag) > 0 {
					jobs = append(jobs, chartJob{"spend-by-tag", func() ([]byte, error) {
						return homebox.RenderBarChartPNG("Spend by tag", summary.ByTag)
					}})
				}
				if len(summary.ByMonth) > 0 {
					jobs = append(jobs, chartJob{"spend-over-time", func() ([]byte, error) {
						return homebox.RenderLineChartPNG("Spend over time", summary.ByMonth)
					}})
				}

				var binaries []homebox.BinaryResponse
				for _, job := range jobs {
					pngBytes, err := job.render()
					if err != nil {
						value["chartsError"] = fmt.Sprintf("Charts could not be rendered: %v", err)
						binaries = nil
						break
					}
					binaries = append(binaries, homebox.BinaryResponse{
						Kind:     "binary",
						Data:     base64.StdEncoding.EncodeToString(pngBytes),
						MimeType: "image/png",
						URI:      fmt.Sprintf("homebox-mcp://reporting/%s.png", job.name),
					})
				}

				return ToolContentResult{
					Kind:     "tool-content",
					Value:    value,
					Binaries: binaries,
				}, nil
			},
		},
	}
}
