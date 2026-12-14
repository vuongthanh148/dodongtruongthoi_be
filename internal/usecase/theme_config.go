package usecase

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

// Theme ids the storefront knows (frontend src/lib/theme-config.ts). "auto" is only valid as the
// manual override (settings key active_theme) and means "follow the schedule".
var themeIDs = []string{"default", "tet", "christmas", "dong-dem"}

var validEffectTypes = map[string]bool{"none": true, "petals": true, "snow": true, "embers": true}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type themeConfigError struct{ msg string }

func (e themeConfigError) Error() string { return "invalid theme_config: " + e.msg }
func (e themeConfigError) Unwrap() error { return domain.ErrInvalidInput }

type themeColors struct {
	Primary    string `json:"primary"`
	Accent     string `json:"accent"`
	Background string `json:"background"`
	Surface    string `json:"surface"`
	Text       string `json:"text"`
}

type themeBanner struct {
	Active   bool   `json:"active"`
	Image    string `json:"image"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
	CTALabel string `json:"ctaLabel"`
	CTALink  string `json:"ctaLink"`
}

type themeEffect struct {
	Type      string `json:"type"`
	Enabled   bool   `json:"enabled"`
	Intensity int    `json:"intensity"`
}

type themeEntry struct {
	Colors themeColors `json:"colors"`
	Banner themeBanner `json:"banner"`
	Effect themeEffect `json:"effect"`
}

type themeWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type themeConfig struct {
	Version  int `json:"version"`
	Schedule struct {
		Enabled bool                   `json:"enabled"`
		Windows map[string]themeWindow `json:"windows"`
	} `json:"schedule"`
	Themes map[string]themeEntry `json:"themes"`
}

func validThemeOverride(id string) bool {
	if id == "auto" {
		return true
	}
	for _, t := range themeIDs {
		if t == id {
			return true
		}
	}
	return false
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// safeLink allows site paths and http(s) URLs only (no javascript:, data:, protocol-relative).
func safeLink(s string) bool {
	if strings.HasPrefix(s, "//") {
		return false
	}
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// ValidateThemeConfig checks the JSON stored in the theme_config setting. The storefront also
// tolerates a bad value (it falls back to the seeded defaults); this keeps the CMS from saving one.
func ValidateThemeConfig(raw string) error {
	var cfg themeConfig
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return themeConfigError{"not valid JSON of the expected shape: " + err.Error()}
	}
	for _, id := range themeIDs {
		th, ok := cfg.Themes[id]
		if !ok {
			return themeConfigError{fmt.Sprintf("theme %q is missing", id)}
		}
		for name, v := range map[string]string{
			"primary": th.Colors.Primary, "accent": th.Colors.Accent, "background": th.Colors.Background,
			"surface": th.Colors.Surface, "text": th.Colors.Text,
		} {
			if !hexColor.MatchString(v) {
				return themeConfigError{fmt.Sprintf("%s.colors.%s must be a #rrggbb colour", id, name)}
			}
		}
		if !validEffectTypes[th.Effect.Type] {
			return themeConfigError{fmt.Sprintf("%s.effect.type %q is not one of none, petals, snow, embers", id, th.Effect.Type)}
		}
		if th.Effect.Intensity < 0 || th.Effect.Intensity > 100 {
			return themeConfigError{fmt.Sprintf("%s.effect.intensity must be 0 to 100", id)}
		}
		b := th.Banner
		if len([]rune(b.Title)) > 120 || len([]rune(b.Subtitle)) > 300 || len([]rune(b.CTALabel)) > 40 {
			return themeConfigError{fmt.Sprintf("%s.banner text is too long", id)}
		}
		if b.Active && (strings.TrimSpace(b.Title) == "" || b.Image == "") {
			return themeConfigError{fmt.Sprintf("%s.banner is active but has no title or image", id)}
		}
		if b.Image != "" && !(strings.HasPrefix(b.Image, "https://") || strings.HasPrefix(b.Image, "/")) || strings.HasPrefix(b.Image, "//") {
			return themeConfigError{fmt.Sprintf("%s.banner.image must be an https URL or a site path", id)}
		}
		if b.CTALink != "" && !safeLink(b.CTALink) {
			return themeConfigError{fmt.Sprintf("%s.banner.ctaLink must be a site path or http(s) URL", id)}
		}
	}
	for _, id := range []string{"christmas", "tet"} {
		w, ok := cfg.Schedule.Windows[id]
		if !ok {
			return themeConfigError{fmt.Sprintf("schedule window for %q is missing", id)}
		}
		if !validDate(w.Start) || !validDate(w.End) {
			return themeConfigError{fmt.Sprintf("schedule %s dates must be YYYY-MM-DD", id)}
		}
		if w.End < w.Start {
			return themeConfigError{fmt.Sprintf("schedule %s ends before it starts", id)}
		}
	}
	return nil
}
