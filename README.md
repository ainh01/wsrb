# wsrb — Go server, port 3032, no .env

Stdlib only. No dependencies, no database, no `.env`. All state is in RAM
and is lost on restart. Port is fixed in `main.go` (`3032`).

## Run

```sh
go run .
# or
go build -o wsrb . && ./wsrb
# http://localhost:3032
```

Go 1.23+ is required. The Go toolchain is not bundled in this repo.

## Docker (Linux Alpine)

```sh
docker build -t wsrb . && docker run -d --rm -p 3032:3032 --name wsrb wsrb
# http://localhost:3032
# -d runs it detached, so your terminal stays free. Without -d, docker run
# stays in the foreground showing the log, and typing ls etc. does nothing.
# Check it: docker ps && curl -s localhost:3032/api/v1/config
```

Multi-stage: `golang:1.23-alpine` builds a static binary, `alpine:3.20`
runs it as `nobody`. No `.env`, no volume (RAM only, so there is nothing
to persist). To stop: `docker stop wsrb` (removes itself with `--rm`).
To rebuild after a code change, run the same one-liner again.

## Pages (same server serves front + back)

- `/` — Trade to Main: config the auto-trade. No live-state section on the
  page. A red **Reset server** button clears all RAM data (config back to
  defaults, receivers, batches, senders, users, servers, all tracks) — with
  a confirm step, and it cannot be undone. It does not bring back the demo
  seed accounts.
- `/trackstat` — Trackstat: shows nothing by default. Enter real usernames
  (not display names), click Track. One `POST /api/v1/trackstat/query`
  returns all requested accounts.

## Trade to Main

Config is the wsr b.org page, minus the removed fields: no private server
link(s), no trade-server retry. Max senders 1–20 (default 10), server limit 24.

- Each receiver (main + extras) is on its own public server, identified by
  the `job_id` it reports in a heartbeat.
- Batch queue is 10 at a time: `effective = min(10, max_senders, 24 - player_count)`.
  A `doing` batch is fixed; only `waiting` batches are recalculated.
- Batch full → next receiver; if all receivers are busy, the sender waits in
  a `waiting` batch. A 0-sender batch is allowed, at most one per receiver
  (it gets a sender immediately, so it stops being 0).
- A batch is `done` only when every sender in it is `traded` / `nothing_left`
  / `disconnected`. Disconnect marks the slot done so the batch is not
  blocked; that sender re-registers into a *new* batch, never the same one.

## Trackstat

Executors post scans; the frontend only asks for the accounts it shows.

- `POST /api/v1/tracks` — `{username, jobid, currentplayer, maxplayer,
  client_version, executor, items: [...]}`. Unknown fields (pet id, gear id,
  unit id, …) are ignored and never stored.
- Stacking: same variant = one row. Variant = item + kind + rarity +
  star_rank + meta (skin / enchant / mutation). Quantity sums, so
  `Hero Of Academa` posted as 50 + 30 + 19 is stored and shown as `x99`,
  and `Phoenix x1` stays one row. This is what stops the store flooding.
- `POST /api/v1/trackstat/query` — `{"usernames": ["a", "b"]}` → latest
  track + stacked items per requested username, in one call. Accounts never
  asked for are never sent, so the page does not lag with all accounts.
  `GET /api/v1/trackstat?usernames=a,b` does the same for a quick check.
- `tradeable` (account) = at least one item passes the tradeable rule
  (gear rarity ≥ 4 / char tradeable, not equipped, not locked, not
  `smith_pending`) and the account is not blocked; the reason is in
  `trade_block_reason`. Per-item `tradeable` is stored separately.
- In RAM, at most 20 tracks per user and 10,000 server polls are kept.

Demo seed (in-memory only, posted through the real stacking path):
`DemoFarmer01` (Hero Of Academa x99, Phoenix x1, Soul King x1, Wish Dragon x1)
and `DemoFarmer02`. Type them on `/trackstat` or use “Fill demo accounts”.

## API

```
GET  /api/v1/config
PUT  /api/v1/config
POST /api/v1/reset                          # wipe all RAM data, config back to defaults
GET  /api/v1/receivers
POST /api/v1/receivers/heartbeat            {username, job_id, player_count}
GET  /api/v1/receivers/{username}/next-batch
POST /api/v1/receivers/{username}/batches/{id}/start
POST /api/v1/senders/register               {username}
GET  /api/v1/senders/{username}/poll        # assignment + trade manifest (config ∩ latest track)
POST /api/v1/senders/{username}/report      {batch_id, outcome: traded|nothing_left, items_traded}
POST /api/v1/senders/{username}/disconnect  {batch_id}
GET  /api/v1/batches
GET  /api/v1/senders
POST /api/v1/tracks                         # executor scan, stacked on write
POST /api/v1/trackstat/query                {usernames: [...]}  # 1 call, N accounts
```

Example — post a track, then query it:

```sh
curl -s -X POST localhost:3032/api/v1/tracks -H 'Content-Type: application/json' -d '{
  "username": "DemoFarmer01", "jobid": "job-1", "currentplayer": 12, "maxplayer": 24,
  "items": [
    {"item": "Hero Of Academa", "kind": "char", "rarity": 7, "quantity": 50, "value": 120, "tradeable": true},
    {"item": "Hero Of Academa", "kind": "char", "rarity": 7, "quantity": 49, "value": 120, "tradeable": true}
  ]}'
curl -s -X POST localhost:3032/api/v1/trackstat/query -H 'Content-Type: application/json' -d '{"usernames": ["DemoFarmer01"]}'
```
