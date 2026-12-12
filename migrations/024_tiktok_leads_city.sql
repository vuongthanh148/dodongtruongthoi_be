-- Migration 024: city of a TikTok lead (the profile form asks for phone + city).
-- Existing rows are filled from the answers kept in raw_payload.

ALTER TABLE tiktok_leads ADD COLUMN IF NOT EXISTS city TEXT NOT NULL DEFAULT '';

UPDATE tiktok_leads
SET city = COALESCE(
    jsonb_path_query_first(raw_payload,
        '$.**.changes[*] ? (@.field like_regex "^city$" flag "i").value') #>> '{}',
    '')
WHERE city = '' AND jsonb_typeof(raw_payload) = 'object';
