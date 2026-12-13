-- Attach the three Cội Nguồn photos already in the image library (uploaded via Admin > Ảnh).
-- Skips any photo that is missing from the library or already attached to the product.
DO $$
DECLARE
  r RECORD;
  v_id TEXT;
  v_order INT;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM products WHERE id = 'coi-nguon-que-huong') THEN
    RETURN;
  END IF;
  FOR r IN
    SELECT * FROM (VALUES
      ('coi-nguon-127x237-hang-thuong-7tr', 'thường'),
      ('coi-nguon-127x237-hang-ki-9tr5',    'chạm kĩ hơn'),
      ('coi-nguon-installed-photo',         NULL)
    ) AS t(img_name, hang)
  LOOP
    SELECT i.id INTO v_id FROM images i
     WHERE i.name ILIKE r.img_name || '%'
     ORDER BY i.created_at DESC LIMIT 1;
    CONTINUE WHEN v_id IS NULL;
    CONTINUE WHEN EXISTS (SELECT 1 FROM product_images WHERE product_id = 'coi-nguon-que-huong' AND image_id = v_id);
    SELECT COALESCE(MAX(sort_order) + 1, 0) INTO v_order FROM product_images WHERE product_id = 'coi-nguon-que-huong';
    INSERT INTO product_images (id, product_id, image_id, sort_order)
    VALUES ('coi-nguon-que-huong-pi-' || substr(md5(v_id), 1, 8), 'coi-nguon-que-huong', v_id, v_order);
    IF r.hang IS NOT NULL THEN
      INSERT INTO product_image_attrs (product_image_id, attr_key, attr_value)
      VALUES ('coi-nguon-que-huong-pi-' || substr(md5(v_id), 1, 8), 'hang', r.hang);
    END IF;
  END LOOP;
END $$;
