-- Migration 023: tiktok_connection
-- One row holding the TikTok authorization for lead sync. The access token is
-- stored encrypted (AES-GCM, key derived from the app secret), never in plain text.

CREATE TABLE IF NOT EXISTS tiktok_connection (
    id                      SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    access_token_enc        TEXT NOT NULL,
    scope                   TEXT NOT NULL DEFAULT '',
    advertiser_ids          TEXT NOT NULL DEFAULT '',
    authorized_at           TIMESTAMPTZ NOT NULL,
    subscription_id         TEXT NOT NULL DEFAULT '',
    subscription_ok         BOOLEAN NOT NULL DEFAULT FALSE,
    subscription_error      TEXT NOT NULL DEFAULT '',
    subscription_checked_at TIMESTAMPTZ
);
