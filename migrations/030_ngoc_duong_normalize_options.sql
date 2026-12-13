-- Ngọc Đường Phú Quý was set up in the CMS with option key "chatlieu" and capitalised values
-- ("Đồng vàng"), unlike every other model (key "chat_lieu", values "đồng vàng"). The default
-- variant then pointed at a key that did not exist, so the page showed "Chất liệu —".
-- Same key and values as the other models, default gỗ sồi + đồng vàng. Runs only while the odd key is present.
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM products WHERE id = 'ngoc-duong-phu-quy'
                   AND variant_options @> '[{"key":"chatlieu"}]'::jsonb) THEN
    RETURN;
  END IF;

  UPDATE products SET
    variant_options = (
      SELECT jsonb_agg(
        CASE WHEN o->>'key' = 'chatlieu'
             THEN jsonb_set(jsonb_set(o, '{key}', '"chat_lieu"'), '{values}',
                            (SELECT jsonb_agg(replace(v, 'Đồng', 'đồng')) FROM jsonb_array_elements_text(o->'values') v))
             ELSE o END ORDER BY ord)
      FROM jsonb_array_elements(variant_options) WITH ORDINALITY AS t(o, ord)),
    default_variant = '{"khung":"gỗ sồi","chat_lieu":"đồng vàng"}'::jsonb
  WHERE id = 'ngoc-duong-phu-quy';

  UPDATE product_skus SET
    attrs = (attrs - 'chatlieu') || jsonb_build_object('chat_lieu', replace(replace(attrs->>'chatlieu', 'Đồng', 'đồng'), 'Đ', 'đ'))
  WHERE product_id = 'ngoc-duong-phu-quy' AND attrs ? 'chatlieu';
END $$;
