-- Real price data (Thành, 2026-12-13): the agreed price matrix as priced SKUs.
--  * Cội Nguồn Quê Hương: sizes 90x170 / 127x237 / 155x255; priced options khung x chất liệu x hạng (36 SKUs).
--    Applied once, only while the product has no SKU with a "hang" attribute, so a later CMS edit is never overwritten.
--  * Thuận Buồm Xuôi Gió, Chim Công, Bữa Tiệc Ly: created INACTIVE (no photos yet). Each has one price level, equal to
--    Cội Nguồn's finer-tier (chạm kĩ hơn) row. Photos are attached and the product activated in the CMS.

CREATE OR REPLACE FUNCTION pg_temp.put_priced(
  p_id TEXT, p_options JSONB, p_default JSONB, p_sizes JSONB, p_skus JSONB
) RETURNS VOID LANGUAGE plpgsql AS $$
DECLARE s JSONB; k JSONB; i INT := 0; j INT := 0; minp BIGINT;
BEGIN
  DELETE FROM product_sizes WHERE product_id = p_id;
  DELETE FROM product_skus WHERE product_id = p_id;
  FOR s IN SELECT * FROM jsonb_array_elements(p_sizes) LOOP
    i := i + 1;
    INSERT INTO product_sizes (product_id, size_label, size_code, price, sort_order)
    VALUES (p_id, s->>'label', s->>'code', (s->>'price')::BIGINT, i);
  END LOOP;
  FOR k IN SELECT * FROM jsonb_array_elements(p_skus) LOOP
    j := j + 1;
    INSERT INTO product_skus (id, product_id, size_code, attrs, price, sort_order)
    VALUES ('sku_' || p_id || '_' || j, p_id, k->>'size', k->'attrs', (k->>'price')::BIGINT, j);
  END LOOP;
  SELECT MIN((x->>'price')::BIGINT) INTO minp FROM jsonb_array_elements(p_skus) x;
  UPDATE products SET variant_options = p_options, default_variant = p_default, base_price = minp, requires_size = true
  WHERE id = p_id;
END $$;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM products WHERE id = 'coi-nguon-que-huong')
     AND NOT EXISTS (SELECT 1 FROM product_skus WHERE product_id = 'coi-nguon-que-huong' AND attrs ? 'hang') THEN
    PERFORM pg_temp.put_priced('coi-nguon-que-huong',
      '[{"key": "khung", "label": "Khung", "values": ["gỗ sồi", "hương đá", "lim"], "priced": true}, {"key": "chat_lieu", "label": "Chất liệu", "values": ["đồng vàng", "đồng đỏ"], "priced": true}, {"key": "hang", "label": "Hạng", "values": ["thường", "chạm kĩ hơn"], "priced": true}]'::jsonb, '{"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "thường"}'::jsonb,
      '[{"label": "90×170 cm", "code": "90-170", "price": 5000000}, {"label": "127×237 cm", "code": "127-237", "price": 7000000}, {"label": "155×255 cm", "code": "155-255", "price": 13500000}]'::jsonb,
      '[{"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 5000000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 6000000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 5500000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 6500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 7000000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 8000000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 9300000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 7000000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 8000000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 9300000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 7000000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 9000000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 9500000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 10500000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 10000000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 11000000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 14000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 10000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 11000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 14000000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 13500000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 15000000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 14500000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 17000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 19500000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "thường"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "thường"}, "price": 17000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng", "hang": "chạm kĩ hơn"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ", "hang": "chạm kĩ hơn"}, "price": 19500000}]'::jsonb);
  END IF;
END $$;

INSERT INTO products (id, title, subtitle, category_id, base_price, description, requires_size, is_active, sort_order)
SELECT 'thuan-buom-xuoi-gio', 'Thuận Buồm Xuôi Gió', 'Tranh đồng thủ công', c.id, 5500000, 'Tranh đồng Thuận Buồm Xuôi Gió, chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.', true, false, 20
FROM categories c WHERE c.slug = 'tranh-dong'
ON CONFLICT (id) DO NOTHING;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM products WHERE id = 'thuan-buom-xuoi-gio')
     AND NOT EXISTS (SELECT 1 FROM product_skus WHERE product_id = 'thuan-buom-xuoi-gio') THEN
    PERFORM pg_temp.put_priced('thuan-buom-xuoi-gio',
      '[{"key": "khung", "label": "Khung", "values": ["gỗ sồi", "hương đá", "lim"], "priced": true}, {"key": "chat_lieu", "label": "Chất liệu", "values": ["đồng vàng", "đồng đỏ"], "priced": true}]'::jsonb, '{"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}'::jsonb,
      '[{"label": "90×170 cm", "code": "90-170", "price": 5500000}, {"label": "127×237 cm", "code": "127-237", "price": 9500000}, {"label": "155×255 cm", "code": "155-255", "price": 14500000}]'::jsonb,
      '[{"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 5500000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 6500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 9500000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 10500000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 14500000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 19500000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 19500000}]'::jsonb);
  END IF;
END $$;

INSERT INTO products (id, title, subtitle, category_id, base_price, description, requires_size, is_active, sort_order)
SELECT 'chim-cong', 'Chim Công', 'Tranh đồng thủ công', c.id, 5500000, 'Tranh đồng Chim Công, chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.', true, false, 21
FROM categories c WHERE c.slug = 'tranh-dong'
ON CONFLICT (id) DO NOTHING;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM products WHERE id = 'chim-cong')
     AND NOT EXISTS (SELECT 1 FROM product_skus WHERE product_id = 'chim-cong') THEN
    PERFORM pg_temp.put_priced('chim-cong',
      '[{"key": "khung", "label": "Khung", "values": ["gỗ sồi", "hương đá", "lim"], "priced": true}, {"key": "chat_lieu", "label": "Chất liệu", "values": ["đồng vàng", "đồng đỏ"], "priced": true}]'::jsonb, '{"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}'::jsonb,
      '[{"label": "90×170 cm", "code": "90-170", "price": 5500000}, {"label": "127×237 cm", "code": "127-237", "price": 9500000}, {"label": "155×255 cm", "code": "155-255", "price": 14500000}]'::jsonb,
      '[{"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 5500000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 6500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 9500000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 10500000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 14500000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 19500000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 19500000}]'::jsonb);
  END IF;
END $$;

INSERT INTO products (id, title, subtitle, category_id, base_price, description, requires_size, is_active, sort_order)
SELECT 'bua-tiec-ly', 'Bữa Tiệc Ly', 'Tranh đồng thủ công', c.id, 5500000, 'Tranh đồng Bữa Tiệc Ly, chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.', true, false, 22
FROM categories c WHERE c.slug = 'tranh-dong'
ON CONFLICT (id) DO NOTHING;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM products WHERE id = 'bua-tiec-ly')
     AND NOT EXISTS (SELECT 1 FROM product_skus WHERE product_id = 'bua-tiec-ly') THEN
    PERFORM pg_temp.put_priced('bua-tiec-ly',
      '[{"key": "khung", "label": "Khung", "values": ["gỗ sồi", "hương đá", "lim"], "priced": true}, {"key": "chat_lieu", "label": "Chất liệu", "values": ["đồng vàng", "đồng đỏ"], "priced": true}]'::jsonb, '{"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}'::jsonb,
      '[{"label": "90×170 cm", "code": "90-170", "price": 5500000}, {"label": "127×237 cm", "code": "127-237", "price": 9500000}, {"label": "155×255 cm", "code": "155-255", "price": 14500000}]'::jsonb,
      '[{"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 5500000}, {"size": "90-170", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 6500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 8500000}, {"size": "90-170", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 9300000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 9500000}, {"size": "127-237", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 10500000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 12800000}, {"size": "127-237", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 14000000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng vàng"}, "price": 14500000}, {"size": "155-255", "attrs": {"khung": "gỗ sồi", "chat_lieu": "đồng đỏ"}, "price": 16000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "hương đá", "chat_lieu": "đồng đỏ"}, "price": 19500000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng vàng"}, "price": 18000000}, {"size": "155-255", "attrs": {"khung": "lim", "chat_lieu": "đồng đỏ"}, "price": 19500000}]'::jsonb);
  END IF;
END $$;

