# Visitors

Private web-traffic reports for the sites on photon. A weekly
[GoAccess](https://goaccess.io/) run turns each site's Apache access log into
static HTML, and Visitors serves those reports at **logs.sstools.co**. Only one
account can see them: the owner, who signs in through the Portiko provider at
**accounts.sstools.co**.

- **Go server** (`cmd/visitors`). Handles the Portiko sign-in, the owner check
  and the report files, and embeds the SPA so it ships as a single binary.
- **Svelte SPA** (`web/`). Shows a site list, a week picker and the selected
  report in a sandboxed iframe.
- **Generator** (`scripts/generate-reports.sh`). Writes each site's weekly and
  all-time reports.

## How it fits together

```
/var/log/httpd/sites/<site>/access_log*        Apache, one folder per site (vhostlog format)
        │  Saturday 04:00 Pacific: visitors-reports.timer
        ▼
generate-reports.sh ──► /var/lib/visitors/goaccess/<site>/   GoAccess persistent DB (all-time)
        │
        ▼
/var/lib/visitors/reports/<site>/latest.html                 all history
/var/lib/visitors/reports/<site>/2026-W48.html               one ISO week (+ .json beside each page)
/var/lib/visitors/reports/<site>/2026-W48-ai.html            the same week's AI-agent traffic
        │
        ▼
visitors (127.0.0.1:$PORT) ◄── Apache logs.sstools.co ◄── browser, signed in at accounts.sstools.co
```

The weekly report covers the ISO week that just ended. That week is also added
to the site's GoAccess database, so `latest.html` keeps building past
logrotate's 14 days. Each week is added once. Running the same week again
rebuilds its report but doesn't count it twice. Lines matching `EXCLUDE` are
dropped before counting; the default drops calendar polling of `/sf/ical`.
GoAccess's `--ignore-crawlers` filters known bots. To report a specific week,
set `WEEK=2026-W47`.

**People and AI agents.** Each site's week is split in two before GoAccess
sees it. A line is AI traffic if its User-Agent contains a token from
`scripts/ai-agents.list` (coding agents such as `claude-code`, assistants
fetching for someone such as `ChatGPT-User`, and AI crawlers such as `GPTBot`),
or if its path is an MCP endpoint (`AI_PATHS`, default `/mcp` and `/admin/mcp`).
Everything else is the People report, which still drops GoAccess's known
crawlers. AI traffic gets its own reports, `<week>-ai` and `latest-ai`, with
their own all-time database, and only once a site has some. Its Browsers panel
names each agent, because the same list is GoAccess's `--browsers-file`. To
classify a new agent, add a line to the list; it applies from the next run.

## Access rules

- **Every route needs sign-in** except `/healthz` and `/auth/*`. That includes
  the SPA and its assets.
- **Signed in isn't enough.** Three roles:
  - **Admin** (`OWNER_SUB`) reads every report and manages access (`#/admin`).
    While `OWNER_SUB` is unset nobody sees a report, and the SPA shows the
    signed-in visitor their subject so it can be pasted into the config.
  - **Reader**: someone who accepted an invite. Reads exactly the reports
    granted to them (zero or more, each one `<site>/<report>`, e.g.
    `sstools.co/2026-W48`); `/api/sites` lists only those. The admin can
    change or remove a reader's grants at any time.
  - **Anyone else** signed in gets 403 for every report.
- **Invites.** The admin picks reports and gets a link,
  `$BASE_URL/invite/<token>`, shown once: only the token's SHA-256 is stored.
  It works once, for 14 days, and can be revoked. The invitee signs in (they
  need an account at the provider, whose sign-up needs a registration code the
  admin sends separately) and accepts; a second invite to the same account adds
  to their grants. The admin can't accept an invite, so their click can't use
  up someone else's link. The weekly generator blanks `/invite/<token>` in the
  logs it feeds GoAccess, since reports can be shared.
- **State.** Readers and invites live in `$STATE_DIR/access.json`
  (`/var/lib/visitors/state`, created by systemd's `StateDirectory=`),
  rewritten atomically. With `STATE_DIR` unset, Visitors is admin-only.
- **Changes are same-origin.** Every POST, PUT and DELETE goes through the
  same `Origin` / `Sec-Fetch-Site` check as sign-out.
- **Fails closed.** Until the provider has been reached, every protected route
  answers 503.
- **Reports are sandboxed.** They're served with `Content-Security-Policy:
  sandbox allow-scripts allow-downloads` and no network access. Their inline scripts run in an
  opaque origin, so they can't use this site's cookies or API. GoAccess's
  saved display preferences don't persist as a result (it handles the missing
  `localStorage`). The policy allows `'unsafe-eval'` because GoAccess compiles
  its panel templates with Hogan, which uses `new Function`; without it a report
  never leaves its loading screen ("No authentication provided."). Eval adds
  little here: the script already runs inline, in an opaque origin, under
  `default-src 'none'`, so it can neither read this site nor reach the network.
  `allow-downloads` lets the report's "Export as JSON" save its `data:` URL.
  The iframe's `sandbox` attribute carries the same two flags.
  That export points the report frame at a `data:` URL, which Safari checks
  against the app's `frame-src`, so `frame-src` also allows `data:` (such a
  document is opaque-origin and keeps the frame's sandbox). Each report also
  has a server-written `<report>.json`, served as an attachment by the header's
  "Download JSON".
- **Only expected names are served.** A site must be hostname-shaped and a
  report must be `latest` or `YYYY-Www`. Files are opened through `os.Root`,
  so no path or symlink can reach outside `REPORTS_DIR`.
- **Sign-out** is POST-only and same-origin. It ends the session at the
  provider too.
- Sessions are kept in memory, so you sign in again after a restart.

## Configuration

See `deploy/config.env.example`.

| Variable | Meaning |
|---|---|
| `BASE_URL` | Public origin, e.g. `https://logs.sstools.co`. Callback is `$BASE_URL/auth/callback` |
| `REPORTS_DIR` | Folder the generator writes |
| `PORTIKO_ISSUER` | `https://accounts.sstools.co` |
| `PORTIKO_CLIENT_ID` / `PORTIKO_CLIENT_SECRET` | The client registered at the provider |
| `PORTIKO_CRYPTO_KEY` | 64 hex characters (`openssl rand -hex 32`) |
| `OWNER_SUB` | The admin: reads every report and invites readers |
| `STATE_DIR` | Folder for `access.json` (readers, grants, invites). The unit sets `/var/lib/visitors/state`; unset means admin-only |
| `PORT` or `ADDR` | Listen on `127.0.0.1:$PORT`, or a full address |
| `INSECURE=1` | Local development only: allows http URLs |

Register the client with these URIs:

- Redirect: `https://logs.sstools.co/auth/callback`
- Post-logout redirect: `https://logs.sstools.co/`
- Back-channel logout: `https://logs.sstools.co/auth/backchannel`
- Scopes: `profile` and `email`

## Build

```sh
make test       # go test + vitest
make check      # go vet + svelte-check
make build      # bin/visitors for this machine
make release    # bin/visitors-linux-arm64, static, for photon
```

Build on the Mac and deploy only the binary. photon has no Go or Node.

## Deploy (photon)

1. Create a `visitors` system user, and `/opt/visitors/releases/<version>/`
   containing `visitors` and `generate-reports.sh`. Point a `current` symlink
   at that release.
2. Create `/var/lib/visitors/{reports,goaccess}`. Make `reports` owned by
   `root:visitors` with mode `0750`.
3. Install `deploy/config.env.example` as `/etc/visitors/config.env`
   (`root:root`, `0600`), and add a port drop-in from the port registry.
4. Install the `deploy/visitors.service`, `visitors-reports.service` and
   `visitors-reports.timer` units, then enable `visitors` and the timer.
5. Add an Apache vhost `001-logs.sstools.co-le-ssl.conf` that proxies to
   `127.0.0.1:$PORT`, sets `X-Forwarded-Proto https` and uses the
   `sstools.co-wildcard` certificate.
6. Install GoAccess 1.5 or later. Amazon Linux 2023 doesn't package it, so build
   a static arm64 binary off-box: `scripts/build-goaccess.sh` (zig, musl) writes
   `bin/goaccess-linux-arm64`; install it as `/usr/local/bin/goaccess`.

## Local development

```sh
cp .env.example .env              # fill in a dev client from accounts.sstools.co
mkdir -p tmp && scripts/generate-reports.sh /path/to/logs tmp/reports tmp/goaccess
make dev                          # Go server on :8080
cd web && npm run dev             # optional: Vite on :5173, proxying /api, /auth, /reports
```
