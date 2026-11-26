# tududi-ics

A small stateless service that turns your [tududi](https://github.com/chrisvel/tududi) tasks into a
read-only **iCalendar (ICS) feed**, so tasks with a due date show up on the right days in any
calendar app (Google Calendar, Apple Calendar, Outlook, Thunderbird, …).

tududi's own CalDAV server publishes tasks as to-dos (`VTODO`), which many calendar apps don't
show (and Google Calendar can't subscribe to CalDAV at all). This service publishes them as events.

## How it works

```
calendar app ──GET /cal/<token>.ics──▶ tududi-ics ──Bearer tt_…──▶ tududi API
             ◀──── VEVENTs ────────────┘
```

- You paste a tududi **API key** into the web page. The service checks it against tududi and
  encrypts it (AES-256-GCM, key derived from `ENCRYPTION_KEY`) into the feed URL.
- On every feed request the token is decrypted and tududi is asked for the tasks **as you**.
  Nothing is stored: no database, no sessions. Permissions are whatever tududi grants that key.
- A leaked feed URL exposes only this read-only feed, not the API key.
  **Revoke the API key in tududi to disable every link made from it.**
- Rotating `ENCRYPTION_KEY` invalidates all existing links.

### What ends up in the feed

- Unfinished tasks (not done / archived / cancelled) with a due date between today and
  `weeks` weeks ahead (inclusive).
- Due date without time → all-day event. With time → event of `estimated_minutes`
  (or `EVENT_MINUTES`) length, in the timezone from your tududi profile.
- Overdue tasks: shown as all-day events **on today**, prefixed with ⚠ (`overdue=hide` to drop them).
- Summary = task name (Markdown links become plain text; the URLs go to the description).
  Description = project, tags, links, note and a link back to the task in tududi.
- Events are `TRANSP:TRANSPARENT`, so tasks don't mark you as busy.

### Feed URL options

Options live in the query string, so they can be changed without generating a new token
(the web page updates the link live):

| Parameter | Default | Meaning |
|---|---|---|
| `weeks` | `DEFAULT_WEEKS` | How many weeks ahead to include (1…`MAX_WEEKS`) |
| `overdue` | `today` | `today` = show overdue tasks on today, `hide` = leave them out |
| `name` | `tududi` | Calendar display name |

## Configuration

All configuration is via environment variables.

| Variable | Required | Default | Description |
|---|---|---|---|
| `TUDUDI_URL` | yes | | tududi base URL the service calls, e.g. `http://tududi.tools.svc.cluster.local` |
| `ENCRYPTION_KEY` | yes | | ≥ 32 characters, e.g. `openssl rand -hex 32` |
| `TUDUDI_PUBLIC_URL` | no | `TUDUDI_URL` | Public tududi URL for "open task" links and the API key hint |
| `BASE_PATH` | no | *(empty)* | Path prefix when served under a sub-path, e.g. `/feed` |
| `PUBLIC_URL` | no | browser origin | Origin used in generated links, e.g. `https://todo.example.com` |
| `LISTEN_ADDR` | no | `:8080` | |
| `DEFAULT_WEEKS` | no | `4` | |
| `MAX_WEEKS` | no | `52` | |
| `DEFAULT_TZ` | no | `UTC` | Used when the tududi profile has no timezone |
| `EVENT_MINUTES` | no | `30` | Length of timed events without an estimate |
| `CACHE_TTL` | no | `5m` | `Cache-Control` max-age and suggested refresh interval of the feed |
| `REQUEST_TIMEOUT` | no | `20s` | Timeout for calls to tududi |

## Endpoints

| Path | |
|---|---|
| `GET {BASE_PATH}/` | Web page to build a feed link |
| `POST {BASE_PATH}/api/link` | `{"apiKey":"tt_…"}` → `{"token":"…","email":"…"}` (validates the key with tududi) |
| `GET {BASE_PATH}/cal/<token>.ics` | The feed |
| `GET /healthz` | Liveness / readiness |

Request logs never contain tokens (`/cal/***`). The page sends `Referrer-Policy: no-referrer`.

## Run

```sh
docker build -t tududi-ics .
docker run --rm -p 8080:8080 \
  -e TUDUDI_URL=https://todo.example.com \
  -e ENCRYPTION_KEY="$(openssl rand -hex 32)" \
  tududi-ics
# open http://localhost:8080/
```

Serving it under the tududi domain (e.g. `https://todo.example.com/feed/`): set `BASE_PATH=/feed`
and route `PathPrefix(/feed)` on that host to this service in your reverse proxy.

## Develop

```sh
go test ./...
go run .   # with TUDUDI_URL and ENCRYPTION_KEY set
```

No third-party dependencies; Go 1.24+.

## Notes

- Calendar apps poll on their own schedule. Google Calendar refreshes subscribed feeds only every
  few hours; Apple Calendar lets you pick the interval.
- Recurring tasks appear once, at their next due date as stored in tududi.
- Each event links back to the task at `{TUDUDI_PUBLIC_URL}/task/<uid>`.
