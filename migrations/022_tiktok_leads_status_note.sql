-- Migration 022: follow-up tracking for TikTok leads
-- status: new (chưa tư vấn) / consulted (đã tư vấn) / ordered (đã đặt) / declined (từ chối)

ALTER TABLE tiktok_leads
    ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'new'
        CHECK (status IN ('new', 'consulted', 'ordered', 'declined')),
    ADD COLUMN IF NOT EXISTS note TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS status_changed_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_tiktok_leads_status ON tiktok_leads (status);
