package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/config"
	httpdelivery "github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/delivery/http/handler"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/database"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/storage"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/telegram"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/infrastructure/tiktok"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/repository/postgres"
	"github.com/vuongthanh148/dodongtruongthoi_be/internal/usecase"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	ctx := context.Background()

	dbPool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("failed to connect database: %v", err)
	}
	if dbPool == nil {
		log.Fatalf("database connection required; in-memory fallback is not supported")
	}
	defer database.Close(dbPool)
	log.Println("✓ PostgreSQL connected")

	if err := database.Migrate(ctx, dbPool); err != nil {
		log.Fatalf("failed to run migrations: %v", err)
	}
	log.Println("✓ Migrations up to date")

	uploader, err := storage.NewCloudinaryUploader(cfg.CloudinaryCloudName, cfg.CloudinaryAPIKey, cfg.CloudinaryAPISecret)
	if err != nil {
		log.Printf("warning: cloudinary initialization failed: %v", err)
	}
	if uploader != nil && cfg.CloudinaryCloudName != "" {
		log.Println("✓ Cloudinary configured")
	} else {
		log.Println("ℹ Cloudinary not configured (image uploads disabled)")
	}

	healthUsecase := usecase.NewHealthUsecase(cfg.AppName)
	healthHandler := handler.NewHealthHandler(healthUsecase)

	platformUsecase, err := usecase.NewPlatformUsecase(usecase.PlatformUsecaseConfig{
		JWTSecret:        cfg.JWTSecret,
		CategoryRepo:     postgres.NewCategoryRepository(dbPool),
		ProductRepo:      postgres.NewProductRepository(dbPool),
		ProductImageRepo: postgres.NewProductImageRepository(dbPool),
		ProductSizeRepo:  postgres.NewProductSizeRepository(dbPool),
		ProductSKURepo:   postgres.NewProductSKURepository(dbPool),
		ImageRepo:        postgres.NewImageRepository(dbPool),
		CampaignRepo:     postgres.NewCampaignRepository(dbPool),
		ReviewRepo:       postgres.NewReviewRepository(dbPool),
		OrderRepo:        postgres.NewOrderRepository(dbPool),
		LookupAttemptRepo: postgres.NewLookupAttemptRepository(dbPool),
		LookupSessionRepo: postgres.NewLookupSessionRepository(dbPool),
		WishlistRepo:     postgres.NewWishlistRepository(dbPool),
		BannerRepo:       postgres.NewBannerRepository(dbPool),
		ContactRepo:      postgres.NewContactLinkRepository(dbPool),
		ContactMessageRepo: postgres.NewContactMessageRepository(dbPool),
		AdminUserRepo:    postgres.NewAdminUserRepository(dbPool),
		SettingsRepo:     postgres.NewSiteSettingsRepository(dbPool),
		CustomerPhotoRepo: postgres.NewCustomerPhotoRepository(dbPool),
		AuditLogRepo:     postgres.NewAuditLogRepository(dbPool),
		ImageUploader:    uploader,
	})
	if err != nil {
		log.Fatalf("failed to create platform usecase: %v", err)
	}
	log.Println("✓ Using PostgreSQL repositories")

	if err := bootstrapAdmin(ctx, postgres.NewAdminUserRepository(dbPool), cfg.AdminUsername, cfg.AdminPassword); err != nil {
		log.Fatalf("failed to bootstrap admin user: %v", err)
	}

	publicHandler := handler.NewPublicHandler(platformUsecase)
	adminHandler := handler.NewAdminHandler(platformUsecase)
	tiktokLeadUsecase := usecase.NewTikTokLeadUsecase(postgres.NewTikTokLeadRepository(dbPool))
	tiktokLeadHandler := handler.NewTikTokLeadHandler(tiktokLeadUsecase, cfg.TikTokAppSecret, cfg.TikTokWebhookURLToken).AlsoAccept(cfg.TikTokWebhookSecret)
	adminTikTokLeadHandler := handler.NewAdminTikTokLeadHandler(tiktokLeadUsecase)

	tiktokSync, telegramTest, err := newTikTokSync(cfg, dbPool, tiktokLeadUsecase)
	if err != nil {
		log.Fatalf("failed to set up tiktok sync: %v", err)
	}
	router := httpdelivery.NewRouter(cfg, healthHandler, publicHandler, adminHandler, tiktokLeadHandler,
		adminTikTokLeadHandler, handler.NewTikTokOAuthHandler(tiktokSync), handler.NewAdminTikTokSyncHandler(tiktokSync).WithTelegramTest(telegramTest), platformUsecase)

	server := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Printf("%s started on %s in %s mode", cfg.AppName, server.Addr, cfg.AppEnv)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	// Render sets this. Requesting our own public URL keeps a free instance from
	// idling out, because TikTok will not wait for a cold start.
	if url := os.Getenv("RENDER_EXTERNAL_URL"); url != "" {
		go keepAwake(url+"/health", 10*time.Minute)
	}

	healthCtx, stopHealth := context.WithCancel(context.Background())
	defer stopHealth()
	go tiktokSync.RunHealthLoop(healthCtx, 2*time.Minute, 24*time.Hour)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
	log.Println("server stopped")
}

// newTikTokSync wires lead sync. Without TIKTOK_APP_SECRET the token cannot be
// encrypted, so a placeholder key is used and authorizing answers "not configured".
func newTikTokSync(cfg *config.Config, pool *pgxpool.Pool, leads *usecase.TikTokLeadUsecase) (*usecase.TikTokSyncUsecase, func() error, error) {
	secret := cfg.TikTokAppSecret
	boxKey := secret
	if boxKey == "" {
		boxKey = "unconfigured"
	}
	box, err := tiktok.NewBox(boxKey)
	if err != nil {
		return nil, nil, err
	}
	sync := usecase.NewTikTokSyncUsecase(usecase.TikTokSyncConfig{
		AppID: cfg.TikTokAppID, AppSecret: secret, PublicURL: cfg.PublicURL, URLToken: cfg.TikTokWebhookURLToken,
		LibraryID: cfg.TikTokLibraryID, FormPageID: cfg.TikTokFormPageID,
	}, tiktok.NewClient(cfg.TikTokAPIBase, cfg.TikTokAppID, secret),
		postgres.NewTikTokConnectionRepository(pool), postgres.NewTikTokLeadRepository(pool), box)
	leads.AfterIngest = sync.QueueFill
	var telegramTest func() error
	notifier := telegram.New(cfg.TelegramBotToken, cfg.TelegramChatID, cfg.SiteURL)
	if notifier.Enabled() {
		leads.Notifier, sync.Notifier = notifier, notifier
		log.Println("✓ Telegram notifications enabled")
		telegramTest = notifier.SendTest
	} else {
		log.Println("ℹ Telegram notifications skipped (TELEGRAM_BOT_TOKEN/TELEGRAM_CHAT_ID not set)")
	}
	return sync, telegramTest, nil
}

func keepAwake(url string, every time.Duration) {
	client := &http.Client{Timeout: 30 * time.Second}
	for range time.Tick(every) {
		res, err := client.Get(url)
		if err != nil {
			log.Printf("keep-awake ping failed: %v", err)
			continue
		}
		_ = res.Body.Close()
	}
}

// bootstrapAdmin creates an initial admin user from env credentials when none
// with that username exists yet. No-op if credentials are unset. Lets fresh
// deployments (Neon/Render) provision the first admin without manual SQL.
func bootstrapAdmin(ctx context.Context, repo domain.AdminUserRepository, username, password string) error {
	if username == "" || password == "" {
		log.Println("ℹ Admin bootstrap skipped (ADMIN_USERNAME/ADMIN_PASSWORD not set)")
		return nil
	}

	_, exists, err := repo.GetByUsername(ctx, username)
	if err != nil {
		return err
	}
	if exists {
		log.Printf("ℹ Admin user %q already exists, bootstrap skipped", username)
		return nil
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}

	_, err = repo.Create(ctx, domain.AdminUser{
		ID:           uuid.New().String(),
		Username:     username,
		PasswordHash: string(hash),
		IsActive:     true,
		CreatedAt:    time.Now(),
	})
	if err != nil {
		return err
	}
	log.Printf("✓ Admin user %q created via bootstrap", username)
	return nil
}
