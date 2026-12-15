-- The old hotline 0899012288 is retired; the shop hotline is 0912015596 (approved by Thành, 15/12/2026).
-- Only rows still holding the old number are touched, so a hotline edited in the CMS is left alone.
UPDATE site_settings
SET value = '0912015596', updated_at = now()
WHERE key = 'hotline' AND value = '0899012288';

UPDATE contact_links
SET url = replace(url, '0899012288', '0912015596')
WHERE url LIKE '%0899012288%';
