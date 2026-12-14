package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

// seededConfig reads the JSON literal that migration 036 seeds, so the test checks the real seed.
func seededConfig(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../migrations/036_theme_config_dense_home.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`'theme_config', '(\{.*\})'\)`).FindSubmatch(b)
	if m == nil {
		t.Fatal("seed JSON not found in migration 036")
	}
	return strings.ReplaceAll(string(m[1]), "''", "'")
}

func mutate(t *testing.T, raw string, f func(m map[string]any)) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	out, _ := json.Marshal(m)
	return string(out)
}

func theme(m map[string]any, id string) map[string]any {
	return m["themes"].(map[string]any)[id].(map[string]any)
}

func TestValidateThemeConfig_SeedIsValid(t *testing.T) {
	if err := ValidateThemeConfig(seededConfig(t)); err != nil {
		t.Fatalf("seed rejected: %v", err)
	}
}

func TestValidateThemeConfig_Rejects(t *testing.T) {
	seed := seededConfig(t)
	cases := map[string]func(m map[string]any){
		"bad colour":     func(m map[string]any) { theme(m, "tet")["colors"].(map[string]any)["primary"] = "red" },
		"short hex":      func(m map[string]any) { theme(m, "tet")["colors"].(map[string]any)["text"] = "#fff" },
		"unknown effect": func(m map[string]any) { theme(m, "tet")["effect"].(map[string]any)["type"] = "confetti" },
		"intensity high": func(m map[string]any) { theme(m, "tet")["effect"].(map[string]any)["intensity"] = 101 },
		"intensity neg":  func(m map[string]any) { theme(m, "tet")["effect"].(map[string]any)["intensity"] = -1 },
		"js link":        func(m map[string]any) { theme(m, "tet")["banner"].(map[string]any)["ctaLink"] = "javascript:alert(1)" },
		"proto-relative": func(m map[string]any) { theme(m, "tet")["banner"].(map[string]any)["ctaLink"] = "//evil.example" },
		"data image": func(m map[string]any) {
			theme(m, "tet")["banner"].(map[string]any)["image"] = "data:image/png;base64,AAAA"
		},
		"active no image":  func(m map[string]any) { theme(m, "tet")["banner"].(map[string]any)["image"] = "" },
		"bad dark":         func(m map[string]any) { theme(m, "tet")["colors"].(map[string]any)["dark"] = "black" },
		"bad inlay":        func(m map[string]any) { theme(m, "tet")["colors"].(map[string]any)["inlay"] = "gold" },
		"unknown art slot": func(m map[string]any) { theme(m, "tet")["art"].(map[string]any)["middle"] = "/x.webp" },
		"js art":           func(m map[string]any) { theme(m, "tet")["art"].(map[string]any)["footL"] = "javascript:1" },
		"missing theme":    func(m map[string]any) { delete(m["themes"].(map[string]any), "dong-dem") },
		"bad date": func(m map[string]any) {
			m["schedule"].(map[string]any)["windows"].(map[string]any)["tet"].(map[string]any)["start"] = "08/01/2027"
		},
		"end before start": func(m map[string]any) {
			m["schedule"].(map[string]any)["windows"].(map[string]any)["tet"].(map[string]any)["end"] = "2027-01-01"
		},
		"missing window": func(m map[string]any) {
			delete(m["schedule"].(map[string]any)["windows"].(map[string]any), "christmas")
		},
		"unknown field": func(m map[string]any) { m["surprise"] = true },
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			err := ValidateThemeConfig(mutate(t, seed, f))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("error should wrap ErrInvalidInput, got %v", err)
			}
		})
	}
	if err := ValidateThemeConfig("not json"); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestUpdateSettings_ThemeConfigGate(t *testing.T) {
	repo := newFakeSettingsRepo()
	u := NewSettingsUsecase(repo)
	if _, err := u.UpdateSettings(context.Background(), map[string]string{"theme_config": "{}"}); err == nil {
		t.Fatal("empty config accepted")
	}
	if repo.setBulks != 0 {
		t.Fatal("invalid config must not reach the repository")
	}
	if _, err := u.UpdateSettings(context.Background(), map[string]string{"theme_config": seededConfig(t), "active_theme": "auto"}); err != nil {
		t.Fatal(err)
	}
}
