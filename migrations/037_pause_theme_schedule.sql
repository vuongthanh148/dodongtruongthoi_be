-- Pause seasonal auto-scheduling until the dense homepage + themes ship (decision 14/12/2026).
-- Without this, the old UI would switch to the Giáng sinh theme at 15/12 00:00 Asia/Ho_Chi_Minh.
-- Re-enable in the CMS (/admin/themes) when the new UI is live.
UPDATE site_settings
SET value = jsonb_set(value::jsonb, '{schedule,enabled}', 'false'::jsonb)::text
WHERE key = 'theme_config';

INSERT INTO site_settings (key, value) VALUES ('active_theme', 'default')
ON CONFLICT (key) DO UPDATE SET value = 'default';
