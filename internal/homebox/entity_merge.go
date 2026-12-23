package homebox

import (
	"context"
	"fmt"
)

// EntityRef holds an ID reference (e.g. tag or parent).
type EntityRef struct {
	ID string `json:"id"`
}

// EntityTypeRef holds minimal entityType metadata.
type EntityTypeRef struct {
	ID         string `json:"id,omitempty"`
	IsLocation bool   `json:"isLocation,omitempty"`
}

// AttachmentMeta represents attachment metadata on an entity.
type AttachmentMeta struct {
	ID       string `json:"id"`
	MimeType string `json:"mimeType,omitempty"`
	Primary  bool   `json:"primary,omitempty"`
	Title    string `json:"title,omitempty"`
	Type     string `json:"type,omitempty"`
}

// EntityOut represents an entity returned by Homebox's /v1/entities endpoints.
type EntityOut struct {
	ID               string           `json:"id,omitempty"`
	Archived         *bool            `json:"archived,omitempty"`
	AssetID          *string          `json:"assetId,omitempty"`
	Description      *string          `json:"description,omitempty"`
	EntityTypeID     *string          `json:"entityTypeId,omitempty"`
	Fields           any              `json:"fields,omitempty"`
	Insured          *bool            `json:"insured,omitempty"`
	Tags             []EntityRef      `json:"tags,omitempty"`
	LifetimeWarranty *bool            `json:"lifetimeWarranty,omitempty"`
	Parent           *EntityRef       `json:"parent,omitempty"`
	Manufacturer     *string          `json:"manufacturer,omitempty"`
	ModelNumber      *string          `json:"modelNumber,omitempty"`
	Name             *string          `json:"name,omitempty"`
	Notes            *string          `json:"notes,omitempty"`
	PurchaseFrom     *string          `json:"purchaseFrom,omitempty"`
	PurchasePrice    *float64         `json:"purchasePrice,omitempty"`
	PurchaseDate     *string          `json:"purchaseDate,omitempty"`
	Quantity         *float64         `json:"quantity,omitempty"`
	SerialNumber     *string          `json:"serialNumber,omitempty"`
	SoldNotes        *string          `json:"soldNotes,omitempty"`
	SoldPrice        *float64         `json:"soldPrice,omitempty"`
	SoldDate         *string          `json:"soldDate,omitempty"`
	SoldTo           *string          `json:"soldTo,omitempty"`
	WarrantyDetails  *string          `json:"warrantyDetails,omitempty"`
	WarrantyExpires  *string          `json:"warrantyExpires,omitempty"`
	EntityType       *EntityTypeRef   `json:"entityType,omitempty"`
	Attachments      []AttachmentMeta `json:"attachments,omitempty"`
}

// EntityUpdateBodyFromCurrent converts a fetched entity into a full PUT body
// so that omitted fields in a partial update are preserved.
func EntityUpdateBodyFromCurrent(current *EntityOut) map[string]any {
	tagIDs := make([]string, 0, len(current.Tags))
	for _, t := range current.Tags {
		tagIDs = append(tagIDs, t.ID)
	}
	var entityTypeID any
	if current.EntityType != nil && current.EntityType.ID != "" {
		entityTypeID = current.EntityType.ID
	}
	var parentID any
	if current.Parent != nil && current.Parent.ID != "" {
		parentID = current.Parent.ID
	}
	body := map[string]any{
		"archived":         current.Archived,
		"assetId":          current.AssetID,
		"description":      current.Description,
		"entityTypeId":     entityTypeID,
		"fields":           current.Fields,
		"insured":          current.Insured,
		"tagIds":           tagIDs,
		"lifetimeWarranty": current.LifetimeWarranty,
		"manufacturer":     current.Manufacturer,
		"modelNumber":      current.ModelNumber,
		"name":             current.Name,
		"notes":            current.Notes,
		"parentId":         parentID,
		"purchaseFrom":     current.PurchaseFrom,
		"purchasePrice":    current.PurchasePrice,
		"purchaseDate":     current.PurchaseDate,
		"quantity":         current.Quantity,
		"serialNumber":     current.SerialNumber,
		"soldNotes":        current.SoldNotes,
		"soldPrice":        current.SoldPrice,
		"soldDate":         current.SoldDate,
		"soldTo":           current.SoldTo,
		"warrantyDetails":  current.WarrantyDetails,
		"warrantyExpires":  current.WarrantyExpires,
	}
	return body
}

// AssertEntityKind checks whether entity matches expected ("item" or "location").
func AssertEntityKind(entity *EntityOut, expected, id string) error {
	actual := "item"
	if entity != nil && entity.EntityType != nil && entity.EntityType.IsLocation {
		actual = "location"
	}
	if actual != expected {
		return fmt.Errorf(`%s is an entity of type %q, not %q -- use the %ss_* tools for it instead.`, id, actual, expected, actual)
	}
	return nil
}

// FetchEntityOfKind fetches /v1/entities/{id} and verifies it is the expected kind.
func FetchEntityOfKind(ctx context.Context, client *Client, id, expected string) (*EntityOut, error) {
	var entity EntityOut
	if err := client.GetJSON(ctx, "/v1/entities/"+id, nil, &entity); err != nil {
		return nil, err
	}
	if err := AssertEntityKind(&entity, expected, id); err != nil {
		return nil, err
	}
	return &entity, nil
}
