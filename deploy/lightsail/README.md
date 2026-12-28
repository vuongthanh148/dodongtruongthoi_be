# API on its own server (Lightsail)

Ubuntu 24.04, 1 GB, Singapore. Docker runs two containers: `dodong-api` (this repo's Dockerfile) and
`dodong-caddy` (HTTPS for `api.dodong.store`). The shop keeps running unchanged on Render until the
switch; Render is the way back.

Only ports 22 and 443 are open. Caddy gets its certificate over port 443 (TLS-ALPN), so the DNS record
for `api.dodong.store` must point at the server and must be **DNS only** (no Cloudflare proxy) before
Caddy first starts.

## 1. First install

```bash
ssh ubuntu@<server>
git clone https://github.com/vuongthanh148/dodongtruongthoi_be.git /tmp/dodong-setup
sudo bash /tmp/dodong-setup/deploy/lightsail/setup.sh        # add BRANCH=feat/lightsail to test a branch
```

`setup.sh` can be run again. Make sure you can log in with your SSH key before you close the session:
it turns SSH password login off.

## 2. Secrets (copy from Render)

```bash
sudo cp /opt/dodong/repo/deploy/lightsail/api.env.example /opt/dodong/api.env
sudo chown root:root /opt/dodong/api.env && sudo chmod 600 /opt/dodong/api.env
sudo nano /opt/dodong/api.env
```

In Render: service **dodongtruongthoi-api > Environment**, then copy each value across **as is**.
`api.env.example` says which ones must be identical and why (`JWT_SECRET` keeps admin logins valid;
`TIKTOK_APP_SECRET` decrypts the stored TikTok token). `ADMIN_USERNAME`/`ADMIN_PASSWORD` are not needed.
Values are used exactly as written (no quotes, no escaping).

```bash
sudo /opt/dodong/repo/deploy/lightsail/check-env.sh      # names and lengths only, never values
```

## 3. First deploy

```bash
sudo /opt/dodong/repo/deploy/lightsail/deploy.sh         # builds (a few minutes), tests, switches
curl -s https://api.dodong.store/health
curl -s https://api.dodong.store/version
sudo systemctl enable --now dodong-deploy.timer          # from now on a push to main deploys within ~3 min
```

`BRANCH=feat/lightsail sudo -E ./deploy.sh` deploys another branch once. To make the timer follow another
branch, edit `BRANCH=` in `/opt/dodong/deploy.conf`.

What `deploy.sh` does: fetch, build as `dodong-api:<commit>`, start the new build on a side container
(`dodong-api-candidate`, cache off), wait for `/health` and a real read of `/api/v1/categories`, and
only then switch `dodong-api:current` (old one becomes `previous`). If the new one is not healthy
within 60 s it goes back by itself. A commit that failed is not retried until a newer one arrives
(`FORCE=1` retries). While the container is replaced (a few seconds) requests wait for the new one.

## 4. Day to day

| Task | Command |
| --- | --- |
| Logs (API) | `sudo docker logs -f --tail 100 dodong-api` |
| Logs (Caddy) | `sudo docker logs -f --tail 100 dodong-caddy` |
| Deploy log | `sudo journalctl -u dodong-deploy -n 50` |
| Restart API | `sudo docker restart dodong-api` |
| Status | `sudo docker ps` (both should say `healthy`/`Up`) |
| Roll back | `sudo /opt/dodong/repo/deploy/lightsail/deploy.sh --rollback` (run twice to undo) |
| Google key for /admin/seo | see `docs/SEO_DASHBOARD.md` |
| Stop auto deploy | `sudo systemctl disable --now dodong-deploy.timer` |

Containers start again after a reboot by themselves.

## 5. What is cached

The API keeps public reads (categories, products, banners, campaigns, customer photos, contacts,
settings) in memory for 60 s, so a sleeping database never makes a visitor wait. Orders, order status,
admin and everything per customer are never cached. Any admin write empties the cache, and entries that
carry prices expire when the next campaign starts or ends. Answers carry `X-Cache: hit|stale|miss`.
Turn it off with `PUBLIC_CACHE: "off"` in `docker-compose.yml`, then `deploy.sh`.

## 6. Render and switching back

Render keeps running the same code with the cache off. Its address and secrets are untouched.
TikTok calls this server (`API_PUBLIC_URL`). Moving it is described in `docs/TIKTOK_LEAD_SYNC.md`.

To switch the shop to this server, change the API address of the front end to `https://api.dodong.store`
and redeploy it. **To switch back**, set it to the Render address again and redeploy; nothing else needs
to change. While both run, make admin changes through the one the shop uses: the other server does not
know about the change and can show the old data for 60 s, and once more to the next visitor after that.
