# SEO dashboard (`/admin/seo`)

Search Console and GA4 numbers for staff. The API reads Google once a day at 06:00 (Vietnam) into Postgres
(`seo_source`, `seo_daily`, migration 042). The admin page reads only the database.

| Endpoint (admin login) | What it does |
| --- | --- |
| `GET /api/v1/admin/seo?days=7` or `28` | Stored numbers and the state of each source. Never calls Google. |
| `POST /api/v1/admin/seo/check` | Reads again the sources that are not working. At most every 10 minutes; refused when all is well. |

- **Calls to Google per day:** about 34 (5 search reports, 1 sitemap list, 1 inspection per sitemap page, 2 GA4 batches).
  A read that failed by accident is tried again after 3 hours. A restart does not cause a new read.
- **History:** 16 months, one row per source and day.
- **Failure:** the last good numbers stay; only the state changes. Search and visits fail separately.
- **Search dates** end on the newest day with final data, at the latest 3 days ago. GA4 ends yesterday.
- **Indexed count:** Google's API has no site-wide total, so every page in our sitemap is inspected. When the account
  may not inspect pages, the card says so and the rest still works.
- **Pages under `/admin`** are left out of the page list. They are still inside GA4's user, session and view totals.
- **Render standby** has no key: it never reads Google and never changes the stored state.

## Access and key

Service account `dodong-seo-reader@dodong-seo.iam.gserviceaccount.com`, read-only.

1. Search Console `sc-domain:dodong.store`: Settings > Users and permissions > Add user, **Restricted**.
2. GA4 property `571037633`: Admin > Property access management > +, **Viewer**.
3. Google Cloud project `dodong-seo`: enable **Google Search Console API** and **Google Analytics Data API**.
4. Key, from the owner's own computer (the file is never shown, sent in chat or committed):

   ```bash
   ssh ubuntu@<server> 'sudo /opt/dodong/repo/deploy/lightsail/install-google-key.sh' < key.json
   ```

To replace a key, run step 4 with the new file, then delete the old key in Google Cloud. To switch the dashboard off,
remove the `GOOGLE_SEO_KEY_B64` line from `/opt/dodong/api.env` and recreate the API container.
