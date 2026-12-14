-- Christmas accent was seeded as green (#2e6b4a), which is unreadable on the dark footer and craft band
-- (the accent colour is used as text there). Gold keeps red + gold and stays readable everywhere.
-- Only touches the value if it is still the seeded one, so a CMS edit is left alone.
UPDATE site_settings
   SET value = jsonb_set(value::jsonb, '{themes,christmas,colors,accent}', '"#c9a961"')::text
 WHERE key = 'theme_config'
   AND value::jsonb #>> '{themes,christmas,colors,accent}' = '#2e6b4a';
