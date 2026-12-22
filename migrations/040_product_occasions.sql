-- Gift occasions of a painting, ticked in the CMS. Ids match the storefront (/products?occasion=<id>).
ALTER TABLE products ADD COLUMN IF NOT EXISTS occasions TEXT[] NOT NULL DEFAULT '{}';

-- Start from the choices the storefront had in code, so customers see no change.
UPDATE products SET occasions = '{housewarming,altar-room,longevity,grand-opening}' WHERE id = 'coi-nguon-que-huong';
UPDATE products SET occasions = '{housewarming}'  WHERE id = 'chim-cong';
UPDATE products SET occasions = '{altar-room}'    WHERE id = 'vinh-quy-bai-to';
UPDATE products SET occasions = '{longevity}'     WHERE id = 'ngoc-duong-phu-quy';
UPDATE products SET occasions = '{grand-opening}' WHERE id IN ('ma-dao-thanh-cong', 'thuan-buom-xuoi-gio');
