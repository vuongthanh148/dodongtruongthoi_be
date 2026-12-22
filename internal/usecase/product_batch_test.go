package usecase

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type fakeCampaignRepo struct {
	domain.CampaignRepository
	campaigns []domain.Campaign
	products  map[string][]string
}

func (f *fakeCampaignRepo) List(context.Context, bool) ([]domain.Campaign, error) {
	return f.campaigns, nil
}

func (f *fakeCampaignRepo) GetProductIDs(_ context.Context, id string) ([]string, error) {
	return f.products[id], nil
}

func TestBestCampaignDiscount_LowestRunningPriceWins(t *testing.T) {
	now := time.Now()
	campaign := func(id, kind string, value int64, from, to time.Duration, active bool) domain.Campaign {
		return domain.Campaign{ID: id, DiscountType: kind, DiscountValue: value, StartsAt: now.Add(from), EndsAt: now.Add(to), IsActive: active}
	}
	u := &ProductUsecase{campaignRepo: &fakeCampaignRepo{
		campaigns: []domain.Campaign{
			campaign("fixed", "fixed_amount", 500, -time.Hour, time.Hour, true),
			campaign("percent", "percentage", 10, -time.Hour, time.Hour, true),
			campaign("expired", "percentage", 90, -2*time.Hour, -time.Hour, true),
			campaign("future", "percentage", 90, time.Hour, 2*time.Hour, true),
			campaign("off", "percentage", 90, -time.Hour, time.Hour, false),
		},
		products: map[string][]string{"fixed": {"a", "b"}, "percent": {"a"}, "expired": {"a", "c"}, "future": {"a"}, "off": {"a"}},
	}}
	running, err := u.runningCampaigns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		product, want string
		found         bool
	}{{"a", "percent", true}, {"b", "fixed", true}, {"c", "", false}} {
		rule, found := bestCampaignDiscount(running, tc.product, 10000)
		if found != tc.found || rule.id != tc.want {
			t.Errorf("product %s: got %q found=%v, want %q found=%v", tc.product, rule.id, found, tc.want, tc.found)
		}
	}
}

func TestInParallel_ReturnsAnError(t *testing.T) {
	boom := errors.New("boom")
	if err := inParallel(func() error { return nil }, func() error { return boom }); !errors.Is(err, boom) {
		t.Errorf("got %v, want boom", err)
	}
}

func TestSetSKUs_RejectsZeroPriceAndKeepsOldPrices(t *testing.T) {
	u, _, skuRepo := newProductUsecaseForTest(1000)
	old := []domain.ProductSKU{{Price: 5000000}}
	skuRepo.byProduct["vinh-quy"] = old

	err := u.SetSKUs(context.Background(), "vinh-quy", []domain.ProductSKU{{Price: 5000000}, {Price: 0}})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("got %v, want ErrInvalidInput", err)
	}
	if !reflect.DeepEqual(skuRepo.byProduct["vinh-quy"], old) {
		t.Error("the old prices were replaced")
	}
}

func TestUpdateProduct_Occasions(t *testing.T) {
	u, productRepo, _ := newProductUsecaseForTest(1000)
	save := func(occasions []string) error {
		_, err := u.UpdateProduct(context.Background(), "vinh-quy", domain.Product{Occasions: occasions}, nil, nil)
		return err
	}
	if err := save([]string{"longevity", "housewarming", "longevity"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"housewarming", "longevity"}
	if got := productRepo.byID["vinh-quy"].Occasions; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// Not sent (older CMS, on/off switch in the product list): nothing changes.
	if err := save(nil); err != nil || !reflect.DeepEqual(productRepo.byID["vinh-quy"].Occasions, want) {
		t.Errorf("omitted occasions changed the product: %v, %v", productRepo.byID["vinh-quy"].Occasions, err)
	}
	if err := save([]string{"birthday"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("unknown occasion: got %v, want ErrInvalidInput", err)
	}
	if err := save([]string{}); err != nil || len(productRepo.byID["vinh-quy"].Occasions) != 0 {
		t.Error("an empty list must clear the occasions")
	}
}

type fakeCustomerPhotoRepo struct {
	domain.CustomerPhotoRepository
	photo domain.CustomerPhoto
}

func (f *fakeCustomerPhotoRepo) Get(context.Context, string) (domain.CustomerPhoto, bool, error) {
	return f.photo, true, nil
}

func (f *fakeCustomerPhotoRepo) Update(_ context.Context, _ string, p domain.CustomerPhoto) (domain.CustomerPhoto, error) {
	f.photo = p
	return p, nil
}

func TestUpdateCustomerPhoto_LinkedPainting(t *testing.T) {
	painting, none := "chim-cong", ""
	repo := &fakeCustomerPhotoRepo{}
	u := NewCustomerPhotoUsecase(repo, nil)
	save := func(productID *string) {
		t.Helper()
		if _, err := u.UpdateCustomerPhoto(context.Background(), "p", nil, true, 0, productID); err != nil {
			t.Fatal(err)
		}
	}
	save(&painting)
	save(nil) // omitted: keep
	if repo.photo.ProductID == nil || *repo.photo.ProductID != painting {
		t.Errorf("omitted product_id lost the link: %v", repo.photo.ProductID)
	}
	save(&none)
	if repo.photo.ProductID != nil {
		t.Errorf("empty product_id must remove the link, got %v", *repo.photo.ProductID)
	}
}
