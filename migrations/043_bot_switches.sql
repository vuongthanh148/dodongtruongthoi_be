-- On/off switch of the Messenger bot, one row per Facebook Page (/admin/bot).
-- page_slug is the folder name of the Page in the bot repository (pages/<slug>).
CREATE TABLE IF NOT EXISTS bot_switches (
    page_slug  text PRIMARY KEY,
    name       text        NOT NULL,
    enabled    boolean     NOT NULL DEFAULT true,
    changed_by text,       -- admin username; null = never changed
    changed_at timestamptz
);

INSERT INTO bot_switches (page_slug, name) VALUES ('gia-linh', 'Tranh Đồng Gia Linh')
ON CONFLICT (page_slug) DO NOTHING;
