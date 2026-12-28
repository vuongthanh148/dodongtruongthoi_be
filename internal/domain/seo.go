package domain

import (
	"context"
	"errors"
	"time"
)

// SEO sources. One Google product each, with its own permission and its own state.
const (
	SEOSearch = "search" // Search Console
	SEOVisits = "visits" // GA4
)

// Reasons a Google read can fail. The admin page shows a different guide for each.
var (
	ErrGoogleBadKey   = errors.New("google rejected the service account key")
	ErrGoogleNoAccess = errors.New("the service account has no access")
	ErrGoogleAPIOff   = errors.New("the google api is not enabled")
	ErrGoogleQuota    = errors.New("google quota reached")
)

// SEOMetrics are the numbers of one day or one range. Search fills the first three, visits the rest.
type SEOMetrics struct {
	Clicks      int64   `json:"clicks,omitempty"`
	Impressions int64   `json:"impressions,omitempty"`
	Position    float64 `json:"position,omitempty"` // 0 = not shown on Google
	Users       int64   `json:"users,omitempty"`
	Sessions    int64   `json:"sessions,omitempty"`
	Views       int64   `json:"views,omitempty"`
}

// SEODay is one calendar day; Day is midnight UTC of that date.
type SEODay struct {
	Day time.Time
	SEOMetrics
}

// SEORow is one line of a top list: a query, a page or a channel.
type SEORow struct {
	Name string `json:"name"`
	SEOMetrics
}

// SEORange holds what cannot be computed from the daily rows.
type SEORange struct {
	From     string      `json:"from"` // YYYY-MM-DD, inclusive
	To       string      `json:"to"`
	Total    *SEOMetrics `json:"total,omitempty"`    // visits only: users of a range are not the sum of its days
	Previous *SEOMetrics `json:"previous,omitempty"` // visits only
	Queries  []SEORow    `json:"queries,omitempty"`
	Pages    []SEORow    `json:"pages,omitempty"`
	Channels []SEORow    `json:"channels,omitempty"`
}

// SEOSitemap is what Search Console knows about the sitemap.
type SEOSitemap struct {
	Submitted  bool   `json:"submitted"`
	Pending    bool   `json:"pending"`
	Errors     int64  `json:"errors"`
	Warnings   int64  `json:"warnings"`
	LastRead   string `json:"last_read,omitempty"` // RFC 3339
	SitemapURL string `json:"url,omitempty"`
}

// SEOPageStatus is a sitemap page that Google has not indexed, with Google's reason.
type SEOPageStatus struct {
	URL    string `json:"url"`
	Reason string `json:"reason"`
}

// SEOIndexing counts the shop's own sitemap pages. Google's API has no site-wide total.
type SEOIndexing struct {
	Total      int             `json:"total"`
	Checked    int             `json:"checked"`
	Indexed    int             `json:"indexed"`
	NotIndexed []SEOPageStatus `json:"not_indexed"`
	// Denied: this permission level may not inspect pages. The counts mean nothing then.
	Denied bool `json:"denied,omitempty"`
}

// SEOReport is the stored result of one read. Ranges is keyed "7" and "28".
type SEOReport struct {
	Ranges   map[string]SEORange `json:"ranges"`
	Sitemap  *SEOSitemap         `json:"sitemap,omitempty"`
	Indexing *SEOIndexing        `json:"indexing,omitempty"`
}

type SEOSource struct {
	State       string
	AttemptedAt *time.Time
	SucceededAt *time.Time
	Data        *SEOReport
}

// SEOPeriod is an inclusive range of dates (YYYY-MM-DD) and the same number of days before it.
type SEOPeriod struct{ From, To, PrevFrom, PrevTo string }

type SEORepository interface {
	// Get returns the source row; a source that was never read is a zero SEOSource.
	Get(ctx context.Context, source string) (SEOSource, error)
	// Claim marks an attempt now and reports true, unless one was made at or after notSince.
	// Atomic, so two running servers cannot both read Google.
	Claim(ctx context.Context, source string, now, notSince time.Time) (bool, error)
	// SaveReport stores a good read and drops days before keepFrom.
	SaveReport(ctx context.Context, source string, data SEOReport, days []SEODay, now, keepFrom time.Time) error
	// SaveFailure changes only the state: the last good report stays.
	SaveFailure(ctx context.Context, source, state string) error
	// Days returns the stored days from..to, oldest first.
	Days(ctx context.Context, source string, from, to time.Time) ([]SEODay, error)
}
