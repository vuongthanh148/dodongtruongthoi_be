-- One opening sentence per model, so the six model pages stop sharing identical text.
-- Only the first sentence changes; sizes, frames, warranty and delivery text stay as they are.
-- Guarded: a description that was edited in the CMS (no longer starting with the old sentence) is left alone.

UPDATE products
SET description = 'Tranh Đồng Mã Đáo Thành Công với đàn ngựa phi nước đại, tượng trưng cho tốc độ, thăng tiến và thành công. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Mã Đáo Thành Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'ma-dao-thanh-cong'
  AND left(description, char_length('Tranh Đồng Mã Đáo Thành Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Mã Đáo Thành Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

UPDATE products
SET description = 'Tranh Đồng Thuận Buồm Xuôi Gió với con thuyền căng buồm ra khơi, lời chúc mọi việc hanh thông, làm ăn thuận lợi. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Thuận Buồm Xuôi Gió được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'thuan-buom-xuoi-gio'
  AND left(description, char_length('Tranh Đồng Thuận Buồm Xuôi Gió được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Thuận Buồm Xuôi Gió được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

UPDATE products
SET description = 'Tranh Đồng Chim Công tượng trưng cho phú quý, may mắn và vẻ đẹp viên mãn. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Chim Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'chim-cong'
  AND left(description, char_length('Tranh Đồng Chim Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Chim Công được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

UPDATE products
SET description = 'Tranh Đồng Vinh Quy Bái Tổ gợi nhớ truyền thống hiếu học, đỗ đạt. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Vinh Quy Bái Tổ được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'vinh-quy-bai-to'
  AND left(description, char_length('Tranh Đồng Vinh Quy Bái Tổ được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Vinh Quy Bái Tổ được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

UPDATE products
SET description = 'Tranh Đồng Ngọc Đường Phú Quý mang ý nghĩa giàu sang, sung túc, đủ đầy. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Ngọc Đường Phú Quý được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'ngoc-duong-phu-quy'
  AND left(description, char_length('Tranh Đồng Ngọc Đường Phú Quý được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Ngọc Đường Phú Quý được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

UPDATE products
SET description = 'Tranh Đồng Bữa Tiệc Ly tái hiện bữa tiệc cuối cùng của Chúa Giêsu cùng các môn đệ. Chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.' || substr(description, char_length('Tranh Đồng Bữa Tiệc Ly được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.') + 1),
    updated_at = now()
WHERE id = 'bua-tiec-ly'
  AND left(description, char_length('Tranh Đồng Bữa Tiệc Ly được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.')) = 'Tranh Đồng Bữa Tiệc Ly được chế tác thủ công tại làng nghề Đại Bái, Bắc Ninh.';

-- Demo category created by an automated test; it leaked its name on the site.
UPDATE categories SET is_active = false
 WHERE slug = 'tranh-phong-canh-122507' OR legacy_id = 'tranh-phong-canh-122507';
