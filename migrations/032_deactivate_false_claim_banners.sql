-- Homepage hero banners that make claims the shop does not stand behind, or that are demo/placeholder text:
--   "Giảm giá 30% cho tất cả sản phẩm", "Ưu đãi mùa lễ - Giảm sâu" (no discounts),
--   "Giao hàng miễn phí với mọi đơn trên 5 triệu" (delivery is free on every order),
--   "50 năm", "Ưu đãi đặc biệt 122541", "Hình ảnh mới cho banner trang chủ" (placeholders),
--   and two banners whose link (/about, /collections/bestsellers) is a 404.
-- Deactivated, not deleted: they can be switched back on in the CMS.
UPDATE banners
   SET is_active = false
 WHERE title IN (
   'Tết 2026 - Ưu Đãi Đặc Biệt',
   'Về Chúng Tôi',
   'Giao Hàng Miễn Phí',
   'Ưu đãi đặc biệt 122541',
   'Ưu đãi mùa lễ - Giảm sâu',
   'Chất Lượng Tuyệt Vời',
   'Nơi Tạo Ra Chất Lượng',
   'Bộ sưu tập đồng mỹ nghệ'
 );

-- The banners that stay pointed at a category that has no product; send them to the product list.
UPDATE banners
   SET link_url = '/products'
 WHERE is_active
   AND link_url = '/categories/tranh-phong-thuy';
