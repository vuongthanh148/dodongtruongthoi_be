-- SEO dashboard (/admin/seo). Google is read once a day; the admin page only reads these tables.

-- One row per source: 'search' (Search Console) and 'visits' (GA4).
CREATE TABLE IF NOT EXISTS seo_source (
    source       text PRIMARY KEY CHECK (source IN ('search', 'visits')),
    state        text NOT NULL DEFAULT '',          -- ok | no_access | api_off | bad_key | quota | error
    attempted_at timestamptz,
    succeeded_at timestamptz,
    data         jsonb                              -- last good report, kept when a later read fails
);

-- Daily history, kept for 16 months.
CREATE TABLE IF NOT EXISTS seo_daily (
    source  text  NOT NULL CHECK (source IN ('search', 'visits')),
    day     date  NOT NULL,
    metrics jsonb NOT NULL,
    PRIMARY KEY (source, day)
);
