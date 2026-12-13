-- Premium models open on gỗ sồi + đồng vàng (the 5,5 triệu entry price at 90x170).
-- Vinh Quy Bái Tổ and Mã Đáo Thành Công were left on đồng đỏ by the CMS pass.
UPDATE products
   SET default_variant = default_variant || '{"khung":"gỗ sồi","chat_lieu":"đồng vàng"}'::jsonb
 WHERE id IN ('vinh-quy-bai-to', 'ma-dao-thanh-cong')
   AND default_variant ->> 'chat_lieu' = 'đồng đỏ';
