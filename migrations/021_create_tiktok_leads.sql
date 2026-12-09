-- Migration 021: tiktok_leads table
-- Leads pushed by TikTok's lead webhook. tiktok_lead_id is the dedupe key
-- because TikTok delivers at least once.

CREATE TABLE IF NOT EXISTS tiktok_leads (
    id              UUID PRIMARY KEY,
    tiktok_lead_id  TEXT NOT NULL UNIQUE,
    form_page_id    TEXT NOT NULL DEFAULT '',
    source          TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL DEFAULT '',
    phone           TEXT NOT NULL DEFAULT '',
    size_answer     TEXT NOT NULL DEFAULT '',
    raw_payload     JSONB NOT NULL,
    lead_created_at TIMESTAMPTZ,
    received_at     TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_tiktok_leads_received_at ON tiktok_leads (received_at DESC);
