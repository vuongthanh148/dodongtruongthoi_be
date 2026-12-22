package domain

import (
	"context"
	"time"
)

// CategoryRepository defines all category data operations
type CategoryRepository interface {
	List(ctx context.Context, includeInactive bool) ([]Category, error)
	Get(ctx context.Context, id string, includeInactive bool) (Category, bool, error)
	Create(ctx context.Context, c Category) (Category, error)
	Update(ctx context.Context, id string, c Category) (Category, error)
	Delete(ctx context.Context, id string) error
}

// ProductRepository defines all product data operations including images and sizes
type ProductRepository interface {
	List(ctx context.Context, q ProductQuery, includeInactive bool) ([]Product, error)
	Get(ctx context.Context, id string, includeInactive bool) (Product, bool, error)
	Create(ctx context.Context, p Product) (Product, error)
	Update(ctx context.Context, id string, p Product) (Product, error)
	Delete(ctx context.Context, id string) error
}

// ImageRepository manages the central image library
type ImageRepository interface {
	List(ctx context.Context) ([]Image, error)
	Get(ctx context.Context, id string) (Image, bool, error)
	Create(ctx context.Context, img Image) (Image, error)
	Update(ctx context.Context, id string, name string) (Image, error)
	Delete(ctx context.Context, id string) error
}

// ProductImageRepository manages product→image join + attrs
type ProductImageRepository interface {
	ListByProduct(ctx context.Context, productID string) ([]ProductImage, error)
	// ListByProducts loads the images of many products at once, grouped by product id.
	ListByProducts(ctx context.Context, productIDs []string) (map[string][]ProductImage, error)
	Get(ctx context.Context, id string) (ProductImage, bool, error)
	Attach(ctx context.Context, img ProductImage) (ProductImage, error)
	SetAttrs(ctx context.Context, productImageID string, attrs []VariantAttr) error
	Detach(ctx context.Context, id string) error
	DetachByProduct(ctx context.Context, productID string) error
}

// ProductSizeRepository defines product size data operations
type ProductSizeRepository interface {
	ListByProduct(ctx context.Context, productID string) ([]ProductSize, error)
	// ListByProducts loads the sizes of many products at once, grouped by product id.
	ListByProducts(ctx context.Context, productIDs []string) (map[string][]ProductSize, error)
	// ReplaceByProduct swaps all sizes of a product in one transaction: all of them or none.
	ReplaceByProduct(ctx context.Context, productID string, sizes []ProductSize) ([]ProductSize, error)
	Get(ctx context.Context, id string) (ProductSize, bool, error)
	Create(ctx context.Context, s ProductSize) (ProductSize, error)
	Update(ctx context.Context, id string, s ProductSize) (ProductSize, error)
	Delete(ctx context.Context, id string) error
	DeleteByProduct(ctx context.Context, productID string) error
}

// ProductSKURepository manages SKU-based pricing (size × variant combo → price)
type ProductSKURepository interface {
	ListByProduct(ctx context.Context, productID string) ([]ProductSKU, error)
	// ListByProducts loads the SKUs of many products at once, grouped by product id.
	ListByProducts(ctx context.Context, productIDs []string) (map[string][]ProductSKU, error)
	SetByProduct(ctx context.Context, productID string, skus []ProductSKU) error
}

// CampaignRepository defines campaign data operations
type CampaignRepository interface {
	List(ctx context.Context, includeInactive bool) ([]Campaign, error)
	Get(ctx context.Context, id string) (Campaign, bool, error)
	Create(ctx context.Context, c Campaign) (Campaign, error)
	Update(ctx context.Context, id string, c Campaign) (Campaign, error)
	Delete(ctx context.Context, id string) error
	SetProducts(ctx context.Context, campaignID string, productIDs []string) error
	GetProductIDs(ctx context.Context, campaignID string) ([]string, error)
}

// ReviewRepository defines review data operations
type ReviewRepository interface {
	List(ctx context.Context, productID string) ([]Review, error)
	// ListByProducts loads the approved reviews of many products at once, grouped by product id.
	ListByProducts(ctx context.Context, productIDs []string) (map[string][]Review, error)
	ListAll(ctx context.Context, approved *bool) ([]Review, error)
	Create(ctx context.Context, rev Review) (Review, error)
	UpdateApproval(ctx context.Context, id string, isApproved bool) error
	Delete(ctx context.Context, id string) error
}

// OrderRepository defines order data operations
type OrderRepository interface {
	List(ctx context.Context, phone *string, status *string, limit int, offset int) ([]Order, error)
	Get(ctx context.Context, id string) (Order, bool, error)
	Create(ctx context.Context, ord Order) (Order, error)
	UpdateStatus(ctx context.Context, id string, status string, adminNote *string) error
	// TransitionStatus sets status to `to` only if the current status is one of `from`.
	// It reports whether a row changed, so callers can detect a concurrent status change.
	TransitionStatus(ctx context.Context, id string, from []string, to string) (bool, error)
	AddItem(ctx context.Context, item OrderItem) (OrderItem, error)
	GetItems(ctx context.Context, orderID string) ([]OrderItem, error)
}

// WishlistRepository defines wishlist data operations
type WishlistRepository interface {
	GetByPhone(ctx context.Context, phone string) ([]WishlistItem, error)
	Add(ctx context.Context, w WishlistItem) (WishlistItem, error)
	Remove(ctx context.Context, phone string, productID string) error
	RemoveByPhone(ctx context.Context, phone string) error
}

// BannerRepository defines banner data operations
type BannerRepository interface {
	List(ctx context.Context, includeInactive bool) ([]Banner, error)
	Get(ctx context.Context, id string) (Banner, bool, error)
	Create(ctx context.Context, b Banner) (Banner, error)
	Update(ctx context.Context, id string, b Banner) (Banner, error)
	Delete(ctx context.Context, id string) error
}

// ContactLinkRepository defines contact link data operations
type ContactLinkRepository interface {
	List(ctx context.Context, includeInactive bool) ([]ContactLink, error)
	Get(ctx context.Context, id string) (ContactLink, bool, error)
	Create(ctx context.Context, c ContactLink) (ContactLink, error)
	Update(ctx context.Context, id string, c ContactLink) (ContactLink, error)
	Delete(ctx context.Context, id string) error
}

// AdminUserRepository defines admin user data operations
type AdminUserRepository interface {
	GetByUsername(ctx context.Context, username string) (AdminUser, bool, error)
	Get(ctx context.Context, id string) (AdminUser, bool, error)
	Create(ctx context.Context, user AdminUser) (AdminUser, error)
	UpdateLastLogin(ctx context.Context, id string) error
	UpdatePassword(ctx context.Context, id string, passwordHash string) error
}

// SiteSettingsRepository defines site settings data operations
type SiteSettingsRepository interface {
	Get(ctx context.Context, key string) (string, error)
	GetAll(ctx context.Context) (map[string]string, error)
	Set(ctx context.Context, key string, value string) error
	SetBulk(ctx context.Context, settings map[string]string) error
}

// CustomerPhotoRepository defines customer lifestyle photo operations
type CustomerPhotoRepository interface {
	List(ctx context.Context, includeInactive bool) ([]CustomerPhoto, error)
	Get(ctx context.Context, id string) (CustomerPhoto, bool, error)
	Create(ctx context.Context, p CustomerPhoto) (CustomerPhoto, error)
	Update(ctx context.Context, id string, p CustomerPhoto) (CustomerPhoto, error)
	Delete(ctx context.Context, id string) error
}

// ContactMessageRepository defines contact message data operations
type ContactMessageRepository interface {
	Create(ctx context.Context, m ContactMessage) (ContactMessage, error)
	// List returns messages newest first; handled nil means no filter.
	List(ctx context.Context, handled *bool) ([]ContactMessage, error)
	// SetHandled returns domain.ErrNotFound when the id does not exist.
	SetHandled(ctx context.Context, id string, handled bool) (ContactMessage, error)
}

// LookupAttemptRepository tracks failed order-lookup code attempts per phone.
type LookupAttemptRepository interface {
	// Get returns the attempt row for phone; ok is false when none exists.
	Get(ctx context.Context, phone string) (LookupAttempt, bool, error)
	// IncrementFailed adds one failure (creating the row if needed) and returns the new count.
	IncrementFailed(ctx context.Context, phone string) (int, error)
	// Lock sets locked_until and resets the failure count.
	Lock(ctx context.Context, phone string, until time.Time) error
	// Reset clears the failure count and any lock.
	Reset(ctx context.Context, phone string) error
}

// LookupSessionRepository stores hashed order-lookup session tokens.
type LookupSessionRepository interface {
	Create(ctx context.Context, s LookupSession) error
	// Get returns the session for tokenHash; ok is false when none exists.
	Get(ctx context.Context, tokenHash string) (LookupSession, bool, error)
}

// AuditLogRepository defines audit log data operations
type AuditLogRepository interface {
	Create(ctx context.Context, entry AuditLog) error
	// List returns audit logs newest first, with optional entityType filter
	List(ctx context.Context, limit int, offset int, entityType *string) ([]AuditLog, error)
}

// TikTokLeadRepository stores leads delivered by TikTok.
type TikTokLeadRepository interface {
	// InsertIgnore stores leads, skipping tiktok_lead_id values already present,
	// and returns how many rows were new.
	InsertIgnore(ctx context.Context, leads []TikTokLead) (int, error)
	// List returns leads newest first without the raw payload; status "" means all.
	List(ctx context.Context, status string, limit int) ([]TikTokLead, error)
	// Get returns one lead including its raw payload, or ErrNotFound.
	Get(ctx context.Context, id string) (TikTokLead, error)
	// Update changes only the fields that are non-nil, or returns ErrNotFound.
	Update(ctx context.Context, id string, status, note *string) (TikTokLead, error)
	// Delete removes a lead for good, or returns ErrNotFound.
	Delete(ctx context.Context, id string) error
	// FillMissing completes rows that were stored without name and phone (an
	// id-only delivery) from fuller data for the same TikTok lead id. Rows that
	// already have a name or phone are left alone. Returns rows changed.
	FillMissing(ctx context.Context, leads []TikTokLead) (int, error)
}

// TikTokConnectionRepository keeps the single TikTok authorization row.
type TikTokConnectionRepository interface {
	// Get returns the connection; ok is false before anyone has authorized.
	Get(ctx context.Context) (conn TikTokConnection, ok bool, err error)
	// SaveToken replaces the token and clears any subscription state.
	SaveToken(ctx context.Context, c TikTokConnection) error
	SaveSubscription(ctx context.Context, subscriptionID string, at time.Time) error
	SaveHealth(ctx context.Context, ok bool, errText string, at time.Time) error
}
