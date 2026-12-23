-- Display-name change for two paintings (ids, slugs, prices, sizes and photos stay as they are):
--   chim-cong          "Tranh Đồng Chim Công"          -> "Tranh Đồng Ngọc Đường Phú Quý"
--   ngoc-duong-phu-quy "Tranh Đồng Ngọc Đường Phú Quý" -> "Tranh Đồng Ngọc Đường Phú Quý nền đen"
-- The two designs are told apart by id filters only, so the shared phrase never mixes them up.
-- Guarded: a title or description already edited in the CMS is left alone, and running this twice changes nothing.
-- No price, slug or order rows are touched: past orders keep the name they were placed with.
--
-- Reverse (manual, only if needed; run the ngoc-duong-phu-quy part FIRST so the names never collide):
--   UPDATE products SET
--     title = CASE WHEN title = 'Tranh Đồng Ngọc Đường Phú Quý nền đen' THEN 'Tranh Đồng Ngọc Đường Phú Quý' ELSE title END,
--     description = replace(description, 'Tranh Đồng Ngọc Đường Phú Quý nền đen', 'Tranh Đồng Ngọc Đường Phú Quý'),
--     updated_at = now()
--   WHERE id = 'ngoc-duong-phu-quy';
--   UPDATE products SET
--     title = CASE WHEN title = 'Tranh Đồng Ngọc Đường Phú Quý' THEN 'Tranh Đồng Chim Công' ELSE title END,
--     description = replace(description, 'Tranh Đồng Ngọc Đường Phú Quý', 'Tranh Đồng Chim Công'),
--     updated_at = now()
--   WHERE id = 'chim-cong';

UPDATE products
SET title = CASE WHEN title = 'Tranh Đồng Ngọc Đường Phú Quý' THEN 'Tranh Đồng Ngọc Đường Phú Quý nền đen' ELSE title END,
    description = CASE
        WHEN description LIKE '%Tranh Đồng Ngọc Đường Phú Quý%'
         AND description NOT LIKE '%Tranh Đồng Ngọc Đường Phú Quý nền đen%'
        THEN replace(description, 'Tranh Đồng Ngọc Đường Phú Quý', 'Tranh Đồng Ngọc Đường Phú Quý nền đen')
        ELSE description END,
    updated_at = now()
WHERE id = 'ngoc-duong-phu-quy'
  AND (title = 'Tranh Đồng Ngọc Đường Phú Quý'
       OR (description LIKE '%Tranh Đồng Ngọc Đường Phú Quý%'
           AND description NOT LIKE '%Tranh Đồng Ngọc Đường Phú Quý nền đen%'));

UPDATE products
SET title = CASE WHEN title = 'Tranh Đồng Chim Công' THEN 'Tranh Đồng Ngọc Đường Phú Quý' ELSE title END,
    description = replace(description, 'Tranh Đồng Chim Công', 'Tranh Đồng Ngọc Đường Phú Quý'),
    updated_at = now()
WHERE id = 'chim-cong'
  AND (title = 'Tranh Đồng Chim Công' OR description LIKE '%Tranh Đồng Chim Công%');
