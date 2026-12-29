package http

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/config"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/handler"
	authmiddleware "github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/middleware"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

func corsMiddleware(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowedOrigins := []string{"*"}
			if len(cfg.CORSOrigins) > 0 {
				allowedOrigins = cfg.CORSOrigins
			}

			origin := r.Header.Get("Origin")
			for _, allowed := range allowedOrigins {
				if allowed == "*" || allowed == origin {
					w.Header().Set("Access-Control-Allow-Origin", allowed)
					if allowed != "*" {
						w.Header().Set("Access-Control-Allow-Origin", origin)
					}
					break
				}
			}

			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, PATCH")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Accept, ngrok-skip-browser-warning, X-Order-Token")
			w.Header().Set("Access-Control-Max-Age", "86400")

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// loggerExceptWebhooks is the request logger minus /webhooks/, whose paths and
// query strings carry secrets. Webhook handlers log their own events.
func loggerExceptWebhooks(next http.Handler) http.Handler {
	logged := middleware.Logger(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// /oauth/ carries a one-time code in the query string: keep it out of logs.
		// The public cache's own internal loads are not visitor requests either.
		if authmiddleware.IsCacheLoad(r.Context()) || strings.HasPrefix(r.URL.Path, "/webhooks/") || strings.HasPrefix(r.URL.Path, "/oauth/") {
			next.ServeHTTP(w, r)
			return
		}
		logged.ServeHTTP(w, r)
	})
}

// contentLanguage marks API answers as Vietnamese.
func contentLanguage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Language", "vi")
		}
		next.ServeHTTP(w, r)
	})
}

// NewRouter builds the routes. publicCache may be nil (cache off).
func NewRouter(
	cfg *config.Config,
	healthHandler *handler.HealthHandler,
	publicHandler *handler.PublicHandler,
	adminHandler *handler.AdminHandler,
	tiktokLeadHandler *handler.TikTokLeadHandler,
	adminTikTokLeadHandler *handler.AdminTikTokLeadHandler,
	tiktokOAuthHandler *handler.TikTokOAuthHandler,
	adminTikTokSyncHandler *handler.AdminTikTokSyncHandler,
	adminSEOHandler *handler.AdminSEOHandler,
	botSwitchHandler *handler.BotSwitchHandler,
	platformUsecase *usecase.PlatformUsecase,
	publicCache *authmiddleware.PublicCache,
) http.Handler {
	r := chi.NewRouter()

	r.Use(corsMiddleware(cfg))
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(loggerExceptWebhooks)
	r.Use(contentLanguage)
	if publicCache != nil {
		// After the logger (hits are still logged) and before routing.
		publicCache.SetRouter(r)
		r.Use(publicCache.Middleware)
	}
	r.Use(middleware.Timeout(30 * time.Second))

	// Per-IP rate limiters for public endpoints (10 req/min per route).
	ordersLimiter := authmiddleware.NewRateLimiter(10, time.Minute)
	ordersListLimiter := authmiddleware.NewRateLimiter(10, time.Minute)
	ordersVerifyLimiter := authmiddleware.NewRateLimiter(10, time.Minute)
	contactMessagesLimiter := authmiddleware.NewRateLimiter(10, time.Minute)

	loginIPLimiter := authmiddleware.NewRateLimiter(10, 15*time.Minute)
	loginGlobalLimiter := authmiddleware.NewRateLimiter(40, 15*time.Minute)
	refreshLimiter := authmiddleware.NewRateLimiter(60, 15*time.Minute)

	r.Get("/health", healthHandler.GetHealth)

	// Commit this instance runs (Render sets RENDER_GIT_COMMIT, deploy.sh sets APP_COMMIT), to confirm a deploy.
	r.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
		commit := os.Getenv("RENDER_GIT_COMMIT")
		if commit == "" {
			commit = os.Getenv("APP_COMMIT")
		}
		if commit == "" {
			commit = "unknown"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"commit": commit})
	})

	// Called by TikTok only. All deliveries share a few source IPs, so the limit
	// is far looser than for shoppers.
	tiktokLimiter := authmiddleware.NewRateLimiter(120, time.Minute)
	r.Group(func(r chi.Router) {
		r.Use(tiktokLimiter.Middleware())
		r.HandleFunc("/webhooks/tiktok-leads", tiktokLeadHandler.Receive)
		r.HandleFunc("/webhooks/tiktok-leads/{token}", tiktokLeadHandler.Receive)
	})

	// Browser redirect from TikTok after consent. Signed state required.
	oauthLimiter := authmiddleware.NewRateLimiter(20, time.Minute)
	r.With(oauthLimiter.Middleware()).Get("/oauth/tiktok/callback", tiktokOAuthHandler.Callback)

	// The Messenger bot asks before each message. Private network only, see State.
	r.Get("/internal/bot-switches/{page}", botSwitchHandler.State)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/health", healthHandler.GetHealth)

		r.Get("/categories", publicHandler.ListCategories)
		r.Get("/categories/{id}", publicHandler.GetCategory)

		r.Get("/products", publicHandler.ListProducts)
		r.Get("/products/{id}", publicHandler.GetProduct)
		r.Get("/products/{id}/reviews", publicHandler.ListProductReviews)
		r.Post("/products/{id}/reviews", publicHandler.SubmitReview)

		r.Get("/banners", publicHandler.ListBanners)
		r.Get("/campaigns", publicHandler.ListCampaigns)
		r.Get("/customer-photos", publicHandler.ListCustomerPhotos)
		r.Get("/contacts", publicHandler.ListContacts)
		r.Get("/settings", publicHandler.GetSettings)

		r.With(contactMessagesLimiter.Middleware()).Post("/contacts/messages", publicHandler.SubmitContactMessage)

		r.With(ordersLimiter.Middleware()).Post("/orders", publicHandler.CreateOrder)
		r.With(ordersListLimiter.Middleware()).Get("/orders", publicHandler.ListOrdersByPhone)
		r.With(ordersVerifyLimiter.Middleware()).Post("/orders/verify", publicHandler.VerifyOrder)
		r.Get("/orders/{id}", publicHandler.GetOrder)
		r.Post("/orders/{id}/cancel", publicHandler.CancelOrder)

		r.Get("/wishlists", publicHandler.GetWishlistByPhone)
		r.Post("/wishlists", publicHandler.SyncWishlist)
		r.Delete("/wishlists/{phone}/{productId}", publicHandler.DeleteWishlistItem)

		r.Route("/admin", func(r chi.Router) {
			// Brute-force guard: per-IP, plus one overall cap that forged
			// addresses cannot dodge. Cost: a flood can briefly block the
			// admin from logging in; an existing session keeps working.
			r.With(
				loginIPLimiter.MiddlewareWithKey(authmiddleware.ProxyClientIP),
				loginGlobalLimiter.MiddlewareWithKey(func(*http.Request) string { return "login" }),
			).Post("/login", adminHandler.Login)
			r.With(refreshLimiter.MiddlewareWithKey(authmiddleware.ProxyClientIP)).Post("/refresh", adminHandler.Refresh)

			r.Group(func(r chi.Router) {
				r.Use(authmiddleware.RequireAdminAuth(platformUsecase))

				r.Get("/products", adminHandler.ListProducts)
				r.Get("/products/{id}", adminHandler.GetProduct)
				r.Post("/products", adminHandler.CreateProduct)
				r.Put("/products/{id}", adminHandler.UpdateProduct)
				r.Delete("/products/{id}", adminHandler.DeleteProduct)
				// Image library
				r.Get("/images", adminHandler.ListImages)
				r.Post("/images", adminHandler.UploadImage)
				r.Put("/images/{id}", adminHandler.RenameImage)
				r.Delete("/images/{id}", adminHandler.DeleteImage)

				// Product images (join table)
				r.Get("/products/{id}/images", adminHandler.ListProductImages)
				r.Post("/products/{id}/images/attach", adminHandler.AttachProductImage)
				r.Put("/products/{id}/images/{imgId}/attrs", adminHandler.SetProductImageAttrs)
				r.Delete("/products/{id}/images/{imgId}", adminHandler.DetachProductImage)
				r.Put("/products/{id}/sizes", adminHandler.SetProductSizes)
				r.Get("/products/{id}/skus", adminHandler.GetProductSKUs)
				r.Put("/products/{id}/skus", adminHandler.SetProductSKUs)

				r.Get("/categories", adminHandler.ListCategories)
				r.Post("/categories", adminHandler.CreateCategory)
				r.Put("/categories/{id}", adminHandler.UpdateCategory)
				r.Delete("/categories/{id}", adminHandler.DeleteCategory)

				r.Get("/campaigns", adminHandler.ListCampaigns)
				r.Post("/campaigns", adminHandler.CreateCampaign)
				r.Put("/campaigns/{id}", adminHandler.UpdateCampaign)
				r.Delete("/campaigns/{id}", adminHandler.DeleteCampaign)
				r.Put("/campaigns/{id}/products", adminHandler.SetCampaignProducts)

				r.Get("/banners", adminHandler.ListBanners)
				r.Post("/banners", adminHandler.CreateBanner)
				r.Put("/banners/{id}", adminHandler.UpdateBanner)
				r.Delete("/banners/{id}", adminHandler.DeleteBanner)

				r.Get("/customer-photos", adminHandler.ListCustomerPhotos)
				r.Post("/customer-photos", adminHandler.UploadCustomerPhoto)
				r.Put("/customer-photos/{id}", adminHandler.UpdateCustomerPhoto)
				r.Delete("/customer-photos/{id}", adminHandler.DeleteCustomerPhoto)

				r.Get("/contacts", adminHandler.ListContacts)
				r.Post("/contacts", adminHandler.CreateContact)
				r.Put("/contacts/{id}", adminHandler.UpdateContact)
				r.Delete("/contacts/{id}", adminHandler.DeleteContact)

				r.Get("/contact-messages", adminHandler.ListContactMessages)
				r.Put("/contact-messages/{id}", adminHandler.SetContactMessageHandled)

				r.Get("/audit-log", adminHandler.ListAuditLogs)

				r.Get("/seo", adminSEOHandler.Get)
				r.Post("/seo/check", adminSEOHandler.Check)

				r.Get("/bot-switches", botSwitchHandler.List)
				r.Put("/bot-switches/{page}", botSwitchHandler.Set)

				r.Get("/tiktok/status", adminTikTokSyncHandler.Status)
				r.Get("/tiktok/authorize-url", adminTikTokSyncHandler.AuthorizeURL)
				r.Post("/tiktok/jobs/{kind}", adminTikTokSyncHandler.StartJob(func(r *http.Request) string { return chi.URLParam(r, "kind") }))
				r.Post("/tiktok/subscription", adminTikTokSyncHandler.Subscribe)
				r.Delete("/tiktok/subscription", adminTikTokSyncHandler.Unsubscribe)
				r.Post("/tiktok/health-check", adminTikTokSyncHandler.HealthCheck)
				r.Post("/tiktok/mock-lead", adminTikTokSyncHandler.MockLead(false))
				r.Delete("/tiktok/mock-lead", adminTikTokSyncHandler.MockLead(true))

				r.Get("/tiktok-leads", adminTikTokLeadHandler.List)
				r.Get("/tiktok-leads/{id}", adminTikTokLeadHandler.Get)
				r.Put("/tiktok-leads/{id}", adminTikTokLeadHandler.Update)
				r.Delete("/tiktok-leads/{id}", adminTikTokLeadHandler.Delete)

				r.Get("/orders", adminHandler.ListOrders)
				r.Get("/orders/{id}", adminHandler.GetOrder)
				r.Put("/orders/{id}/status", adminHandler.UpdateOrderStatus)

				r.Get("/reviews", adminHandler.ListReviews)
				r.Put("/reviews/{id}", adminHandler.UpdateReview)
				r.Delete("/reviews/{id}", adminHandler.DeleteReview)

				r.Get("/settings", adminHandler.GetSettings)
				r.Put("/settings", adminHandler.UpdateSettings)
			})
		})
	})

	return r
}
