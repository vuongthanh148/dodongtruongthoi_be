package domain

import (
	"context"
	"time"
)

// BotSwitch says whether the Messenger bot may answer on one Facebook Page.
type BotSwitch struct {
	PageSlug  string     `json:"page_slug"`
	Name      string     `json:"name"`
	Enabled   bool       `json:"enabled"`
	ChangedBy *string    `json:"changed_by"` // nil = never changed
	ChangedAt *time.Time `json:"changed_at"`
}

type BotSwitchRepository interface {
	List(ctx context.Context) ([]BotSwitch, error)
	// Get returns ErrNotFound for a Page without a switch.
	Get(ctx context.Context, slug string) (BotSwitch, error)
	// Set stores the state, who set it and when, and returns the row. changed is false, and
	// nothing is written, when the switch was already in that state.
	Set(ctx context.Context, slug string, enabled bool, by string, at time.Time) (row BotSwitch, changed bool, err error)
}
