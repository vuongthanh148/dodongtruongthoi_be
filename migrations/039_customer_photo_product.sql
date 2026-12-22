-- A customer photo can be linked to the painting it shows (chosen in the CMS). NULL = not linked yet.
ALTER TABLE customer_photos ADD COLUMN IF NOT EXISTS product_id TEXT REFERENCES products(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_customer_photos_product_id ON customer_photos (product_id);
