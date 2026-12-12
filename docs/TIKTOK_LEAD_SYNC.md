# TikTok lead sync runbook

Leads from the profile / LIVE instant form ("Upgraded form 15/08/26", page 7316012341567602945,
library 7316012341567570177) flow into `tiktok_leads` and show in CMS `/admin/tiktok-leads`.

```
TikTok --webhook--> POST /webhooks/tiktok-leads/<token> --> tiktok_leads --> CMS
         \--(id-only payload)--> download task (CSV) fills name/phone
```

Whether TikTok fires the webhook for **organic** form leads is unproven until step 6.
Step 3 (download) proves whether the API can see organic leads at all.

## Environment (Render service `dodongtruongthoi-api`)

| Variable | Purpose |
|---|---|
| `TIKTOK_APP_ID` | developer app id (Dodong Lead Sync) |
| `TIKTOK_APP_SECRET` | token exchange, OAuth state signing, token encryption. Rotating it means re-authorizing |
| `TIKTOK_WEBHOOK_SECRET` | **leave empty.** TikTok signs webhooks with the app secret, which the server uses. A value here is only an extra accepted secret |
| `TIKTOK_WEBHOOK_URL_TOKEN` | secret path segment of the callback URL |
| `API_PUBLIC_URL` | optional; default `https://dodongtruongthoi-api.onrender.com` |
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
   `https://dodongtruongthoi-api.onrender.com/oauth/tiktok/callback` (replace the placeholder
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

## Telegram notifications

Optional; off unless both `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` are set (`SITE_URL` defaults to
`https://www.dodong.store`). With them set:

- every newly stored lead (webhook or import) sends one message with phone, city, time (Vietnam
  time), source (Tự động / Tải về) and a link to `/admin/tiktok-leads`. A lead delivered as a bare id
  is announced once it has been filled in from TikTok. More than 5 new leads in one batch (a backfill)
  send a single summary.
- a failed daily subscription health check sends a "CẢNH BÁO" message pointing to `/admin/tiktok-sync`.
- sending runs in the background; any failure is logged (`telegram: send failed: status 403 ...`,
  never the token) and never affects storing leads.

Setup:

1. In Telegram, open `@BotFather`, send `/newbot`, give a display name and a username ending in `bot`.
   BotFather replies with the token: `TELEGRAM_BOT_TOKEN`.
2. Open the new bot (the `t.me/<username>` link BotFather gives) and press Start / send any message.
   For a group: add the bot to the group, then send a message in the group.
3. Open `https://api.telegram.org/bot<TOKEN>/getUpdates` in a browser. Find `"chat":{"id":...`: that number
   is `TELEGRAM_CHAT_ID` (negative for groups). Empty `result`: send another message to the bot, reload.
4. Set both on Render and redeploy; the log shows `✓ Telegram notifications enabled`.
5. On `/admin/tiktok-sync` click "Gửi tin thử Telegram": the message arrives in the chat.
