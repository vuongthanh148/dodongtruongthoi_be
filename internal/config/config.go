package config

import (
	"log"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName             string
	AppEnv              string
	Port                string
	DatabaseURL         string
	JWTSecret           string
	CORSOrigins         []string
	CloudinaryCloudName string
	CloudinaryAPIKey    string
	CloudinaryAPISecret string
	AdminUsername       string
	AdminPassword       string

	TikTokWebhookSecret   string // legacy extra signing secret; TikTok signs with the app secret
	TikTokWebhookURLToken string

	// Lead sync (OAuth, download, subscription). The app secret also signs the
	// OAuth state and keys the stored token's encryption.
	TikTokAppID      string
	TikTokAppSecret  string
	TikTokAPIBase    string
	TikTokLibraryID  string
	TikTokFormPageID string
	PublicURL        string // this API's public https URL, no trailing slash

	// SEO dashboard. The key is the service account JSON file as one line of base64; empty = not set up.
	GoogleSEOKey      string
	SearchConsoleSite string
	GA4PropertyID     string
	SitemapURL        string

	PublicCache bool // PUBLIC_CACHE=on: keep public reads in memory (off by default)
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	jwtSecret := getEnv("JWT_SECRET", "")
	if jwtSecret == "" || len(jwtSecret) < 32 {
		log.Fatal("JWT_SECRET must be set and at least 32 characters")
	}

	cfg := &Config{
		AppName:             getEnv("APP_NAME", "app"),
		AppEnv:              getEnv("APP_ENV", "development"),
		Port:                getEnv("PORT", "8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		JWTSecret:           jwtSecret,
		CORSOrigins:         splitAndTrim(os.Getenv("CORS_ORIGINS")),
		CloudinaryCloudName: os.Getenv("CLOUDINARY_CLOUD_NAME"),
		CloudinaryAPIKey:    os.Getenv("CLOUDINARY_API_KEY"),
		CloudinaryAPISecret: os.Getenv("CLOUDINARY_API_SECRET"),
		AdminUsername:       os.Getenv("ADMIN_USERNAME"),
		AdminPassword:       os.Getenv("ADMIN_PASSWORD"),

		TikTokWebhookSecret:   strings.TrimSpace(os.Getenv("TIKTOK_WEBHOOK_SECRET")),
		TikTokWebhookURLToken: strings.TrimSpace(os.Getenv("TIKTOK_WEBHOOK_URL_TOKEN")),

		TikTokAppID:      strings.TrimSpace(os.Getenv("TIKTOK_APP_ID")),
		TikTokAppSecret:  strings.TrimSpace(os.Getenv("TIKTOK_APP_SECRET")),
		TikTokAPIBase:    strings.TrimSpace(os.Getenv("TIKTOK_API_BASE")),
		TikTokLibraryID:  getEnv("TIKTOK_LIBRARY_ID", "7316012341567570177"),
		TikTokFormPageID: getEnv("TIKTOK_FORM_PAGE_ID", "7316012341567602945"),
		// RENDER_EXTERNAL_URL is not used on purpose: the Render standby shares the database, and its
		// daily TikTok check must look for the same subscription as the main server.
		PublicURL: strings.TrimRight(firstNonEmpty(os.Getenv("API_PUBLIC_URL"), "https://api.dodong.store"), "/"),
	}

	cfg.GoogleSEOKey = strings.TrimSpace(os.Getenv("GOOGLE_SEO_KEY_B64"))
	cfg.SearchConsoleSite = getEnv("SEARCH_CONSOLE_SITE", "sc-domain:dodong.store")
	cfg.GA4PropertyID = getEnv("GA4_PROPERTY_ID", "571037633")
	cfg.SitemapURL = getEnv("SITEMAP_URL", "https://www.dodong.store/sitemap.xml")

	cfg.PublicCache = strings.EqualFold(strings.TrimSpace(os.Getenv("PUBLIC_CACHE")), "on")

	return cfg, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func getEnv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

// splitAndTrim parses a comma-separated env value into a clean slice.
func splitAndTrim(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}
