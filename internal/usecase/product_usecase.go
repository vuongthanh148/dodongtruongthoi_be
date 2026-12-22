package usecase

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type ProductUsecase struct {
	productRepo      domain.ProductRepository
	productImageRepo domain.ProductImageRepository
	productSizeRepo  domain.ProductSizeRepository
	productSKURepo   domain.ProductSKURepository
	reviewRepo       domain.ReviewRepository
	campaignRepo     domain.CampaignRepository
	categoryRepo     domain.CategoryRepository
	imageUploader    ImageUploader
}

func NewProductUsecase(
	productRepo domain.ProductRepository,
	productImageRepo domain.ProductImageRepository,
	productSizeRepo domain.ProductSizeRepository,
	productSKURepo domain.ProductSKURepository,
	reviewRepo domain.ReviewRepository,
	campaignRepo domain.CampaignRepository,
	categoryRepo domain.CategoryRepository,
	imageUploader ImageUploader,
) *ProductUsecase {
	return &ProductUsecase{
		productRepo:      productRepo,
		productImageRepo: productImageRepo,
		productSizeRepo:  productSizeRepo,
		productSKURepo:   productSKURepo,
		reviewRepo:       reviewRepo,
		campaignRepo:     campaignRepo,
		categoryRepo:     categoryRepo,
		imageUploader:    imageUploader,
	}
}

func (u *ProductUsecase) ListProducts(ctx context.Context, q domain.ProductQuery, includeInactive bool) ([]ProductPublic, error) {
	products, err := u.productRepo.List(ctx, q, includeInactive)
	if err != nil {
		return nil, err
	}

	items, err := u.buildProductsPublic(ctx, products)
	if err != nil {
		return nil, err
	}

	switch q.Sort {
	case "price_asc":
		sort.Slice(items, func(i, j int) bool {
			return items[i].Price < items[j].Price
		})
	case "price_desc":
		sort.Slice(items, func(i, j int) bool {
			return items[i].Price > items[j].Price
		})
	default:
		sort.Slice(items, func(i, j int) bool {
			if items[i].SortOrder == items[j].SortOrder {
				return items[i].CreatedAt.After(items[j].CreatedAt)
			}
			return items[i].SortOrder < items[j].SortOrder
		})
	}

	if q.Offset > 0 {
		if q.Offset >= len(items) {
			return []ProductPublic{}, nil
		}
		items = items[q.Offset:]
	}
	if q.Limit > 0 && q.Limit < len(items) {
		items = items[:q.Limit]
	}
	return items, nil
}

func (u *ProductUsecase) GetProduct(ctx context.Context, id string, includeInactive bool) (ProductPublic, bool, error) {
	p, ok, err := u.productRepo.Get(ctx, id, includeInactive)
	if err != nil {
		return ProductPublic{}, false, err
	}
	if !ok {
		return ProductPublic{}, false, nil
	}
	items, err := u.buildProductsPublic(ctx, []domain.Product{p})
	if err != nil {
		return ProductPublic{}, true, err
	}
	return items[0], true, nil
}

func (u *ProductUsecase) ListAllProducts(ctx context.Context) ([]ProductPublic, error) {
	products, err := u.productRepo.List(ctx, domain.ProductQuery{}, true)
	if err != nil {
		return nil, err
	}

	items, err := u.buildProductsPublic(ctx, products)
	if err != nil {
		return nil, err
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].SortOrder == items[j].SortOrder {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].SortOrder < items[j].SortOrder
	})
	return items, nil
}

func (u *ProductUsecase) CreateProduct(ctx context.Context, p domain.Product) (domain.Product, error) {
	if strings.TrimSpace(p.ID) == "" {
		return domain.Product{}, fmt.Errorf("%w: product id is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(p.Title) == "" {
		return domain.Product{}, fmt.Errorf("%w: product title is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(p.CategoryID) == "" {
		return domain.Product{}, fmt.Errorf("%w: category_id is required", domain.ErrInvalidInput)
	}
	if p.BasePrice < 0 {
		return domain.Product{}, fmt.Errorf("%w: base_price must not be negative", domain.ErrInvalidInput)
	}

	occasions, err := validOccasions(p.Occasions)
	if err != nil {
		return domain.Product{}, err
	}
	p.Occasions = occasions

	// Verify category exists
	_, ok, err := u.categoryRepo.Get(ctx, p.CategoryID, true)
	if err != nil {
		return domain.Product{}, err
	}
	if !ok {
		return domain.Product{}, fmt.Errorf("%w: category not found", domain.ErrNotFound)
	}

	now := time.Now()
	p.CreatedAt = now
	p.UpdatedAt = now
	p.IsActive = true

	return u.productRepo.Create(ctx, p)
}

func (u *ProductUsecase) UpdateProduct(ctx context.Context, id string, updates domain.Product, isActive *bool, requiresSize *bool) (domain.Product, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Product{}, fmt.Errorf("%w: product id is required", domain.ErrInvalidInput)
	}

	// Get existing product
	existing, ok, err := u.productRepo.Get(ctx, id, true)
	if err != nil {
		return domain.Product{}, err
	}
	if !ok {
		return domain.Product{}, fmt.Errorf("%w: product not found", domain.ErrNotFound)
	}

	if updates.Title != "" {
		existing.Title = updates.Title
	}
	if updates.Subtitle != nil {
		existing.Subtitle = emptyToNil(updates.Subtitle)
	}
	if updates.CategoryID != "" {
		// Verify category exists
		_, ok, err := u.categoryRepo.Get(ctx, updates.CategoryID, true)
		if err != nil {
			return domain.Product{}, err
		}
		if !ok {
			return domain.Product{}, errors.New("category not found")
		}
		existing.CategoryID = updates.CategoryID
	}
	if updates.Badge != nil {
		existing.Badge = emptyToNil(updates.Badge)
	}
	// When SKUs exist their min price is the product's base price; ignore the incoming value.
	skus, err := u.productSKURepo.ListByProduct(ctx, id)
	if err != nil {
		return domain.Product{}, err
	}
	if minPrice, hasSKUs := minSKUPrice(skus); hasSKUs {
		existing.BasePrice = minPrice
	} else if updates.BasePrice > 0 {
		existing.BasePrice = updates.BasePrice
	}
	if updates.Description != nil {
		existing.Description = emptyToNil(updates.Description)
	}
	if updates.Meaning != nil {
		existing.Meaning = emptyToNil(updates.Meaning)
	}
	if updates.ZodiacIDs != nil {
		existing.ZodiacIDs = updates.ZodiacIDs
	}
	if updates.PurposePlace != nil {
		existing.PurposePlace = updates.PurposePlace
	}
	if updates.PurposeUse != nil {
		existing.PurposeUse = updates.PurposeUse
	}
	if updates.PurposeAvoid != nil {
		existing.PurposeAvoid = updates.PurposeAvoid
	}
	if updates.Occasions != nil {
		occasions, err := validOccasions(updates.Occasions)
		if err != nil {
			return domain.Product{}, err
		}
		existing.Occasions = occasions
	}
	if updates.Specs != nil {
		existing.Specs = updates.Specs
	}
	if updates.VariantOptions != nil {
		existing.VariantOptions = updates.VariantOptions
	}
	if updates.DefaultVariant != nil {
		existing.DefaultVariant = updates.DefaultVariant
	}
	if requiresSize != nil {
		existing.RequiresSize = *requiresSize
	}
	if isActive != nil {
		existing.IsActive = *isActive
	}
	existing.SortOrder = updates.SortOrder
	existing.UpdatedAt = time.Now()

	return u.productRepo.Update(ctx, id, existing)
}

// validOccasions returns the known occasions in display order, without repeats. An unknown id is an error.
func validOccasions(ids []string) ([]string, error) {
	chosen := make(map[string]bool, len(ids))
	for _, id := range ids {
		chosen[id] = true
	}
	out := make([]string, 0, len(chosen))
	for _, id := range domain.ProductOccasions {
		if chosen[id] {
			out = append(out, id)
			delete(chosen, id)
		}
	}
	for id := range chosen {
		return nil, fmt.Errorf("%w: unknown occasion %q", domain.ErrInvalidInput, id)
	}
	return out, nil
}

func (u *ProductUsecase) DeleteProduct(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("product id is required")
	}
	return u.productRepo.Delete(ctx, id)
}

func (u *ProductUsecase) SetProductSizes(ctx context.Context, productID string, sizes []domain.ProductSize) ([]domain.ProductSize, error) {
	if productID == "" {
		return nil, errors.New("product id is required")
	}

	// Verify product exists
	_, ok, err := u.productRepo.Get(ctx, productID, true)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("product not found")
	}

	for i := range sizes {
		sizes[i].ProductID = productID
		if sizes[i].ID == "" {
			sizes[i].ID = uuid.New().String()
		}
	}
	return u.productSizeRepo.ReplaceByProduct(ctx, productID, sizes)
}

func (u *ProductUsecase) ListProductImages(ctx context.Context, productID string) ([]domain.ProductImage, error) {
	return u.productImageRepo.ListByProduct(ctx, productID)
}

// AttachImage attaches an existing library image to a product with optional variant attrs.
func (u *ProductUsecase) AttachImage(ctx context.Context, productID string, imageID string, attrs []domain.VariantAttr) (domain.ProductImage, error) {
	_, ok, err := u.productRepo.Get(ctx, productID, true)
	if err != nil {
		return domain.ProductImage{}, err
	}
	if !ok {
		return domain.ProductImage{}, errors.New("product not found")
	}

	existing, err := u.productImageRepo.ListByProduct(ctx, productID)
	if err != nil {
		return domain.ProductImage{}, err
	}

	img := domain.ProductImage{
		ID:        fmt.Sprintf("%s-pi-%s", productID, uuid.NewString()[:8]), // count+1 collided after a detach
		ProductID: productID,
		ImageID:   imageID,
		SortOrder: len(existing),
		Attrs:     attrs,
		CreatedAt: time.Now(),
	}
	return u.productImageRepo.Attach(ctx, img)
}

// SetProductImageAttrs replaces all variant attrs on a product_image.
func (u *ProductUsecase) SetProductImageAttrs(ctx context.Context, productImageID string, attrs []domain.VariantAttr) error {
	return u.productImageRepo.SetAttrs(ctx, productImageID, attrs)
}

// DetachProductImage removes the product→image link (does not delete from library).
func (u *ProductUsecase) DetachProductImage(ctx context.Context, productID, productImageID string) error {
	img, ok, err := u.productImageRepo.Get(ctx, productImageID)
	if err != nil {
		return err
	}
	if !ok || img.ProductID != productID {
		return errors.New("product image not found")
	}
	return u.productImageRepo.Detach(ctx, productImageID)
}

// buildProductsPublic adds prices, sizes, SKUs, images and ratings to products. Everything is loaded for all products
// at once and in parallel, so the time does not grow with the number of products.
func (u *ProductUsecase) buildProductsPublic(ctx context.Context, products []domain.Product) ([]ProductPublic, error) {
	items := make([]ProductPublic, 0, len(products))
	if len(products) == 0 {
		return items, nil
	}
	ids := make([]string, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}

	var (
		campaigns []runningCampaign
		reviews   map[string][]domain.Review
		sizes     map[string][]domain.ProductSize
		images    map[string][]domain.ProductImage
		skus      map[string][]domain.ProductSKU
	)
	err := inParallel(
		func() (err error) { campaigns, err = u.runningCampaigns(ctx); return },
		func() (err error) { reviews, err = u.reviewRepo.ListByProducts(ctx, ids); return },
		func() (err error) { sizes, err = u.productSizeRepo.ListByProducts(ctx, ids); return },
		func() (err error) { images, err = u.productImageRepo.ListByProducts(ctx, ids); return },
		func() (err error) { skus, err = u.productSKURepo.ListByProducts(ctx, ids); return },
	)
	if err != nil {
		return nil, err
	}

	for _, p := range products {
		rule, hasRule := bestCampaignDiscount(campaigns, p.ID, p.BasePrice)
		items = append(items, buildProductPublic(p, rule, hasRule, reviews[p.ID], sizes[p.ID], images[p.ID], skus[p.ID]))
	}
	return items, nil
}

// inParallel runs the loads at the same time and returns the first error, if any.
func inParallel(loads ...func() error) error {
	errs := make([]error, len(loads))
	var wg sync.WaitGroup
	for i, load := range loads {
		wg.Add(1)
		go func(i int, load func() error) {
			defer wg.Done()
			errs[i] = load()
		}(i, load)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func buildProductPublic(
	p domain.Product, rule campaignDiscount, hasRule bool,
	reviews []domain.Review, sizes []domain.ProductSize, images []domain.ProductImage, skus []domain.ProductSKU,
) ProductPublic {
	price := p.BasePrice
	var discountPrice *int64
	if hasRule {
		dp := rule.apply(p.BasePrice)
		discountPrice = &dp
	}
	if images == nil {
		images = []domain.ProductImage{}
	}
	if skus == nil {
		skus = []domain.ProductSKU{}
	}

	// Read the list price of the lowest SKU before any campaign rule is applied.
	listMin, hasSKUMin := minSKUPrice(skus)

	// The same campaign rule applies to every price the storefront reads.
	if hasRule {
		for i := range sizes {
			if sizes[i].Price > 0 {
				sizes[i].ListPrice = sizes[i].Price
				sizes[i].Price = rule.apply(sizes[i].Price)
			}
		}
		for i := range skus {
			if skus[i].Price > 0 {
				skus[i].ListPrice = skus[i].Price
				skus[i].Price = rule.apply(skus[i].Price)
			}
		}
	}

	// With SKUs, the list price is the lowest SKU price; a campaign sale price is applied on top of it.
	if hasSKUMin {
		price = listMin
		discountPrice = nil
		if hasRule {
			sale := rule.apply(listMin)
			discountPrice = &sale
		}
	}

	var campaignID *string
	if hasRule {
		id := rule.id
		campaignID = &id
	}

	rating, count := aggregateRating(reviews)
	return ProductPublic{
		Product:       p,
		Price:         price,
		DiscountPrice: discountPrice,
		CampaignID:    campaignID,
		Sizes:         sizes,
		SKUs:          skus,
		Images:        images,
		Rating:        rating,
		ReviewCount:   count,
	}
}

func (u *ProductUsecase) GetSKUs(ctx context.Context, productID string) ([]domain.ProductSKU, error) {
	return u.productSKURepo.ListByProduct(ctx, productID)
}

// SetSKUs replaces a product's SKUs and, when any are given, sets base_price to the min SKU price.
// The SKU table and product table are separate repos, so this is two sequential writes, not one transaction.
func (u *ProductUsecase) SetSKUs(ctx context.Context, productID string, skus []domain.ProductSKU) error {
	product, ok, err := u.productRepo.Get(ctx, productID, true)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: product not found", domain.ErrNotFound)
	}

	// A price of 0 would put the painting on sale for free.
	for _, s := range skus {
		if s.Price <= 0 {
			return fmt.Errorf("%w: mỗi phiên bản phải có giá lớn hơn 0", domain.ErrInvalidInput)
		}
	}

	if err := u.productSKURepo.SetByProduct(ctx, productID, skus); err != nil {
		return err
	}

	minPrice, hasSKUs := minSKUPrice(skus)
	if !hasSKUs {
		return nil
	}
	product.BasePrice = minPrice
	_, err = u.productRepo.Update(ctx, productID, product)
	return err
}

// minSKUPrice returns the lowest SKU price and whether there is at least one SKU.
func minSKUPrice(skus []domain.ProductSKU) (int64, bool) {
	var minPrice int64
	for _, s := range skus {
		// A variant left at 0 in the admin matrix is unpriced, not free.
		if s.Price > 0 && (minPrice == 0 || s.Price < minPrice) {
			minPrice = s.Price
		}
	}
	return minPrice, minPrice > 0
}

// campaignDiscount is one active campaign's discount rule.
type campaignDiscount struct {
	id    string
	kind  string
	value int64
}

// apply returns price after this discount, never below zero.
func (d campaignDiscount) apply(price int64) int64 {
	var out int64
	switch d.kind {
	case "percentage":
		out = price - (price * d.value / 100)
	case "fixed_amount":
		out = price - d.value
	default:
		out = price
	}
	if out < 0 {
		return 0
	}
	return out
}

// runningCampaign is a campaign that is active now, with the products it covers.
type runningCampaign struct {
	rule     campaignDiscount
	products map[string]bool
}

func (u *ProductUsecase) runningCampaigns(ctx context.Context) ([]runningCampaign, error) {
	campaigns, err := u.campaignRepo.List(ctx, true)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []runningCampaign
	for _, c := range campaigns {
		if !c.IsActive || now.Before(c.StartsAt) || now.After(c.EndsAt) {
			continue
		}
		productIDs, err := u.campaignRepo.GetProductIDs(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		covered := make(map[string]bool, len(productIDs))
		for _, id := range productIDs {
			covered[id] = true
		}
		out = append(out, runningCampaign{
			rule:     campaignDiscount{id: c.ID, kind: c.DiscountType, value: c.DiscountValue},
			products: covered,
		})
	}
	return out, nil
}

// bestCampaignDiscount returns the running campaign rule that gives the lowest price for basePrice.
// found is false when no running campaign includes the product.
func bestCampaignDiscount(campaigns []runningCampaign, productID string, basePrice int64) (best campaignDiscount, found bool) {
	bestPrice := int64(0)
	for _, c := range campaigns {
		if !c.products[productID] {
			continue
		}
		if candidate := c.rule.apply(basePrice); !found || candidate < bestPrice {
			best, bestPrice, found = c.rule, candidate, true
		}
	}
	return best, found
}

// Helper functions for string operations
func split(s, sep string) []string {
	result := make([]string, 0)
	idx := 0
	for {
		pos := findString(s[idx:], sep)
		if pos == -1 {
			result = append(result, s[idx:])
			break
		}
		result = append(result, s[idx:idx+pos])
		idx += pos + len(sep)
	}
	return result
}

func findString(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			if s[i+j] != substr[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func firstIndex(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		match := true
		for j := 0; j < len(substr); j++ {
			if s[i+j] != substr[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
