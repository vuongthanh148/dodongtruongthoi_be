# TikTok lead sync runbook

Leads from the profile / LIVE instant form ("Upgraded form 15/08/26", page 7316012341567602945,
library 7316012341567570177) flow into `tiktok_leads` and show in CMS `/admin/tiktok-leads`.

```
TikTok --webhook--> POST /webhooks/tiktok-leads/<token> --> tiktok_leads --> CMS
         \--(id-only payload)--> download task (CSV) fills name/phone
```

Whether TikTok fires the webhook for **organic** form leads is unproven until step 6.
Step 3 (download) proves whether the API can see organic leads at all.

## Environment (`/opt/dodong/api.env` on the server; same values on the Render standby)

| Variable | Purpose |
|---|---|
| `TIKTOK_APP_ID` | developer app id (Dodong Lead Sync) |
| `TIKTOK_APP_SECRET` | token exchange, OAuth state signing, token encryption. Rotating it means re-authorizing |
| `TIKTOK_WEBHOOK_SECRET` | **leave empty.** TikTok signs webhooks with the app secret, which the server uses. A value here is only an extra accepted secret |
| `TIKTOK_WEBHOOK_URL_TOKEN` | secret path segment of the callback URL |
| `API_PUBLIC_URL` | optional; default `https://api.dodong.store`. Must be the same on every server that shares the database |
| `TIKTOK_LIBRARY_ID`, `TIKTOK_FORM_PAGE_ID` | optional; default to the IDs above |

The access token is **not** an env var: it is stored encrypted (AES-GCM) in table `tiktok_connection`.

## Admin API (Bearer = CMS admin login token)

| Call | Does |
|---|---|
| `GET /api/v1/admin/tiktok/authorize-url` | consent link (valid 30 min) + redirect URL |
| `GET /api/v1/admin/tiktok/status` | connection, subscription, last job (counts only) |
| `POST /api/v1/admin/tiktok/jobs/check` | step 0: library list + download, **counts only**, writes nothing |
| `POST /api/v1/admin/tiktok/jobs/import` | insert leads missing from the CMS + complete id-only rows |
| `POST /api/v1/admin/tiktok/jobs/fill` | only complete id-only rows (runs automatically after an id-only webhook) |
| `POST/DELETE /api/v1/admin/tiktok/subscription` | subscribe by `library_id` (reuses an identical one) / cancel |
| `POST /api/v1/admin/tiktok/health-check` | verify the subscription now |
| `POST/DELETE /api/v1/admin/tiktok/mock-lead` | create / delete the form's test lead (delete looks the lead id up first) |

Jobs run in the background; poll `status` until `job.state` is `done` or `failed`.

## Steps

1. **Muse - portal redirect URL.** In the developer app set the advertiser redirect URL to exactly
   `https://api.dodong.store/oauth/tiktok/callback` (replace the placeholder
   `https://dodong.store/`). Save. Merge + deploy this branch first so the endpoint exists.
2. **Thành - consent.** Muse logs in to the CMS API, calls `authorize-url`, and opens `authorize_url`
   in Thành's Chrome. Thành, as Business Center admin, approves the app for the Business Center
   (the form library). The browser lands on the callback page "Đã kết nối TikTok".
   The link format is `https://business-api.tiktok.com/portal/auth?app_id=...&state=...&redirect_uri=...`;
   if TikTok shows an error, compare with the "advertiser authorization URL" shown in the app's
   portal page and tell me the difference.
3. **Muse - step 0.** `POST jobs/check`, then read `status.job`: `library_found` must be `true`;
   `leads_in_file` should be `2` (the organic leads of 2026-12-09). Report the counts only.
   - `library_found=false` -> the token cannot see library 7316012341567570177 (wrong authorizer / scope).
   - `leads_in_file=0` -> the API does not expose organic leads. Stop; use the fallbacks in the design.
4. **Muse - subscribe.** `POST subscription`, then `POST health-check`; `status.subscribed` must be `true`.
5. **Muse - mock lead.** `POST mock-lead`. If a webhook arrives, the log line
   `tiktok delivery: ... shape=...` lists the payload's key paths (no values). Send me that line:
   it is the real payload shape. Then `DELETE mock-lead`, and delete the test lead in the CMS.
6. **Thành - real test.** Submit the profile form from the phone. Within a minute a row should appear in
   `/admin/tiktok-leads`. If not within 15 minutes, run `jobs/import`: if the lead appears, the API sees
   organic leads but the webhook does not fire -> switch to polling (design fallback 1).
7. **Optional backfill.** `POST jobs/import` once to bring in the 2 leads of 2026-12-09.
   Do not run `import` routinely: it re-adds leads staff deleted in the CMS.

## Moving to another address

1. Change `API_PUBLIC_URL` in `deploy/lightsail/docker-compose.yml` and the default in `internal/config/config.go`; deploy.
2. Subscribe again (`POST subscription`, or the button in the admin). The new subscription is created and
   confirmed first; only then are the ones with our webhook path on another address removed.
3. Send a mock lead, look for `tiktok webhook: signature ok` in the new server's log, delete the mock lead.
4. Set the redirect URL in the TikTok developer app (step 1 above). It only matters for the next consent:
   the stored token keeps working.

## Health and failure modes

- A daily check (first one 2 minutes after boot) confirms TikTok still lists our subscription. On failure
  it logs `ALERT tiktok lead sync unhealthy: ...` and stores the reason in `status.subscription_error`.
  No push alert yet (Telegram deferred).
- Token revoked, or the authorizer loses admin rights -> TikTok drops the subscription silently.
  Fix: repeat steps 2 and 4.
- `lead_source` is `INSTANT_FORM` (the only non-DM value). The form's questions are Phone number + City;
  City is kept in the raw payload, not in the size column.
- Logs never contain tokens, codes, secrets or lead names/phones; `/oauth/` and `/webhooks/` request lines
  are not logged.

## Webhook signature

TikTok does not document the lead webhook's signing string. The server checks `X-Open-Signature` as
HMAC-SHA256 (hex or base64) over the raw body, over the body with `\uXXXX` escapes, and over
`timestamp+body` / `timestamp.body` when a timestamp header is present, with the app secret (and the
legacy `TIKTOK_WEBHOOK_SECRET` if set). Log lines, never containing secrets or lead data:

- `tiktok webhook: signature ok (X-Open-Signature/body)` - the scheme that matched.
- `tiktok webhook: rejected, bad signature (headers=... body_bytes=N secrets_tried=K)` - nothing matched;
  send these header names and sizes so the scheme can be pinned down. Leads are not lost meanwhile:
  `jobs/import` fetches them from TikTok.

`GET /version` returns the commit the instance runs (from `RENDER_GIT_COMMIT`).
