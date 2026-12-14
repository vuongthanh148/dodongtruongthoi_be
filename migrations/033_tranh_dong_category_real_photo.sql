-- The "Tranh Đồng" category picture was a stock photo of a dragon relief (a design placeholder,
-- not a shop product). Use the shop's own installed Cội Nguồn photo, cropped to 3:2 by Cloudinary.
UPDATE categories
   SET image_url = 'https://res.cloudinary.com/dodongtruongthoi/image/upload/c_fill,w_1200,h_800,g_center/v1797127623/library/vrczgvkbyheo0z7gg2sw.jpg'
 WHERE (slug = 'tranh-dong' OR legacy_id = 'tranh-dong')
   AND image_url LIKE '%photo-1638517317391%';
