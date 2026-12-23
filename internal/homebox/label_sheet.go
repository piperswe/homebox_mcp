package homebox

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-pdf/fpdf"
	qrcode "github.com/skip2/go-qrcode"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	mmPerPt = 25.4 / 72.0

	a4WidthMM  = 210.0
	a4HeightMM = 297.0

	marginLeftMM        = 5.0
	marginRightMM       = 5.0
	firstQRTopMM        = 15.0
	marginBottomMM      = 10.0
	rowPitchMM          = 40.0
	qrSideMM            = 30.5
	emojiSideMM         = 3.8
	emojiGapMM          = 1.0
	footerFontSize      = 8.0
	textBaselineBelowPt = 9.921
	emojiBottomBelowPt  = 12.291
)

// LabelEntry describes a single QR label on a generated PDF sheet.
type LabelEntry struct {
	URL     string
	Caption string
	Kind    string // "item", "location", or "url"
}

// ResolvedLabelEntries holds resolved entries and IDs that returned 404.
type ResolvedLabelEntries struct {
	Entries  []LabelEntry
	NotFound []string
}

// ResolveEntityLabelEntries fetches each entity ID to build its label entry.
// 404s are recorded in NotFound rather than aborting the batch.
func ResolveEntityLabelEntries(ctx context.Context, client *Client, webURL string, ids []string) (*ResolvedLabelEntries, error) {
	out := &ResolvedLabelEntries{}
	for _, id := range ids {
		var entity EntityOut
		err := client.GetJSON(ctx, "/v1/entities/"+id, nil, &entity)
		if err != nil {
			if IsNotFound(err) {
				out.NotFound = append(out.NotFound, id)
				continue
			}
			return nil, err
		}
		if entity.ID == "" {
			entity.ID = id
		}
		out.Entries = append(out.Entries, EntityLabelEntry(webURL, &entity))
	}
	return out, nil
}

// EntityLabelEntry builds a LabelEntry for an already-fetched entity.
func EntityLabelEntry(webURL string, entity *EntityOut) LabelEntry {
	id := entity.ID
	isLoc := entity.EntityType != nil && entity.EntityType.IsLocation
	kind := "item"
	if isLoc {
		kind = "location"
	}
	caption := id
	if entity.Name != nil && strings.TrimSpace(*entity.Name) != "" {
		caption = strings.TrimSpace(*entity.Name)
	}
	return LabelEntry{
		URL:     fmt.Sprintf("%s/%s/%s", strings.TrimRight(webURL, "/"), kind, id),
		Caption: caption,
		Kind:    kind,
	}
}

// ItemsWithTag returns non-location items carrying tagID, up to maxItems.
func ItemsWithTag(ctx context.Context, client *Client, tagID string, maxItems int) ([]EntityOut, bool, error) {
	var items []EntityOut
	for page := 1; ; page++ {
		q := url.Values{}
		q.Add("tags", tagID)
		q.Set("page", strconv.Itoa(page))
		q.Set("pageSize", "200")
		raw, err := client.Get(ctx, "/v1/entities", q)
		if err != nil {
			return nil, false, err
		}
		batch := extractEntityList(raw)
		for _, entity := range batch {
			if (entity.EntityType != nil && entity.EntityType.IsLocation) || entity.ID == "" {
				continue
			}
			if len(items) >= maxItems {
				return items, true, nil
			}
			items = append(items, entity)
		}
		if len(batch) < 200 {
			return items, false, nil
		}
	}
}

// URLLabelEntries builds label entries directly from caller-supplied URLs.
func URLLabelEntries(urls []string) []LabelEntry {
	var out []LabelEntry
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		kind := "url"
		if strings.Contains(u, "/location/") {
			kind = "location"
		} else if strings.Contains(u, "/item/") {
			kind = "item"
		}
		out = append(out, LabelEntry{URL: u, Caption: u, Kind: kind})
	}
	return out
}

var nonSlugRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

// LabelSheetFilename returns "<slug>-qr.pdf" for a single item/location label,
// or "qr-sheet.pdf" otherwise.
func LabelSheetFilename(entries []LabelEntry) string {
	if len(entries) == 1 && entries[0].Kind != "url" {
		t := transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)))
		normCap, _, err := transform.String(t, entries[0].Caption)
		if err != nil {
			normCap = entries[0].Caption
		}
		slug := nonSlugRe.ReplaceAllString(normCap, "-")
		slug = strings.Trim(slug, "-")
		if len(slug) > 60 {
			slug = strings.TrimRight(slug[:60], "-")
		}
		if slug != "" {
			return slug + "-qr.pdf"
		}
	}
	return "qr-sheet.pdf"
}

func truncateToWidthMM(pdf *fpdf.Fpdf, text string, maxWidthMM float64) string {
	if pdf.GetStringWidth(text) <= maxWidthMM {
		return text
	}
	r := []rune(text)
	for len(r) > 1 && pdf.GetStringWidth(string(r)+"...") > maxWidthMM {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// GenerateLabelSheetPDF renders a printable A4 PDF of QR code labels using
// pure Go (go-qrcode + go-pdf/fpdf), matching the original label stock layout.
func GenerateLabelSheetPDF(entries []LabelEntry, cols int, brandingText string) ([]byte, error) {
	if len(entries) == 0 {
		return nil, fmt.Errorf("No label entries to render -- resolve at least one item, location, or URL first.")
	}
	if cols <= 0 {
		cols = 5
	}
	if cols > 10 {
		cols = 10
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetFont("Helvetica", "", footerFontSize)
	pdf.SetTextColor(0, 0, 0)

	emojiBytes, err := base64.StdEncoding.DecodeString(LabelEmojiPNGBase64)
	if err != nil {
		return nil, fmt.Errorf("decode label emoji: %w", err)
	}
	pdf.RegisterImageOptionsReader("emoji", fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(emojiBytes))

	cellWidth := (a4WidthMM - marginLeftMM - marginRightMM) / float64(cols)
	qrSide := math.Min(qrSideMM, cellWidth-2.0)
	footerDepthMM := emojiBottomBelowPt * mmPerPt
	usableHeight := a4HeightMM - firstQRTopMM - marginBottomMM - qrSideMM - footerDepthMM
	rows := int(math.Floor(usableHeight/rowPitchMM)) + 1
	if rows < 1 {
		rows = 1
	}
	perPage := cols * rows
	maxTextWidth := cellWidth - emojiSideMM - emojiGapMM - 2.0
	branding := strings.TrimSpace(brandingText)

	qrCache := make(map[string]string)

	pdf.AddPage()
	for i, entry := range entries {
		indexOnPage := i % perPage
		if i > 0 && indexOnPage == 0 {
			pdf.AddPage()
		}
		row := indexOnPage / cols
		col := indexOnPage % cols
		centerX := marginLeftMM + float64(col)*cellWidth + cellWidth/2.0
		qrTop := firstQRTopMM + float64(row)*rowPitchMM
		qrBottom := qrTop + qrSide

		imgName, ok := qrCache[entry.URL]
		if !ok {
			q, err := qrcode.New(entry.URL, qrcode.Medium)
			if err != nil {
				return nil, fmt.Errorf("generate QR code for %q: %w", entry.URL, err)
			}
			// Disable default 4-module border and use 2-module quiet zone to match original labels.
			q.DisableBorder = true
			pngBytes, err := encodeQRWithQuietZone(q, 2, 400)
			if err != nil {
				return nil, fmt.Errorf("encode QR code PNG for %q: %w", entry.URL, err)
			}
			imgName = fmt.Sprintf("qr-%d", len(qrCache))
			pdf.RegisterImageOptionsReader(imgName, fpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(pngBytes))
			qrCache[entry.URL] = imgName
		}

		pdf.ImageOptions(imgName, centerX-qrSide/2.0, qrTop, qrSide, qrSide, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		footer := ""
		textWidth := 0.0
		if branding != "" {
			footer = truncateToWidthMM(pdf, branding, maxTextWidth)
			textWidth = pdf.GetStringWidth(footer)
		}
		groupWidth := emojiSideMM
		if footer != "" {
			groupWidth += emojiGapMM + textWidth
		}
		startX := centerX - groupWidth/2.0

		emojiTop := qrBottom + emojiBottomBelowPt*mmPerPt - emojiSideMM
		pdf.ImageOptions("emoji", startX, emojiTop, emojiSideMM, emojiSideMM, false, fpdf.ImageOptions{ImageType: "PNG"}, 0, "")

		if footer != "" {
			baselineY := qrBottom + textBaselineBelowPt*mmPerPt
			pdf.Text(startX+emojiSideMM+emojiGapMM, baselineY, footer)
		}
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func newGrayWhite(side int) *image.Gray {
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	return img
}

func encodeGrayPNG(buf *bytes.Buffer, img *image.Gray) error {
	return png.Encode(buf, img)
}

func encodeQRWithQuietZone(q *qrcode.QRCode, quietZoneModules, targetSize int) ([]byte, error) {
	bitmap := q.Bitmap()
	n := len(bitmap)
	total := n + 2*quietZoneModules
	scale := targetSize / total
	if scale < 1 {
		scale = 1
	}
	side := total * scale

	// Create a crisp black-and-white RGBA image via a helper.
	return renderQRPNG(bitmap, quietZoneModules, scale, side)
}

func renderQRPNG(bitmap [][]bool, quiet, scale, side int) ([]byte, error) {
	// Use a 1-bit grayscale image for tiny PDF embeds and sharp printing.
	var buf bytes.Buffer
	// Delegate to go-qrcode's own PNG encoder with no border if scale is simple,
	// otherwise draw exact modules.
	img := newGrayWhite(side)
	n := len(bitmap)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if !bitmap[r][c] {
				continue
			}
			y0 := (r + quiet) * scale
			x0 := (c + quiet) * scale
			for y := y0; y < y0+scale; y++ {
				for x := x0; x < x0+scale; x++ {
					img.Pix[y*img.Stride+x] = 0
				}
			}
		}
	}
	if err := encodeGrayPNG(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
