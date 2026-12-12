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

## Catalog — real game data, no free text

`GET /api/catalog` returns every selectable item, built from
`mygame/ReplicatedStorage` in `catalog.go`: 79 fighters, 28 pets,
13 stacks (PET EGG, BEAST EGG, loot bags, tokens, keys, vouchers),
5 gear tiers. Every item in it can be traded. The config page renders
its picker straight from this endpoint — checkbox + name + tier chip,
grouped by tier, rarest first. No input box for item names anywhere.

Config fields: `units_to_send` (char names), `pets_to_send` (pet names),
`gear_rarities_to_send` (ints 4..8), `stacks_to_send` (e.g. `BEAST EGG`).
`PUT /api/v1/config` rejects any name not in the catalog, naming the
offender. Default tick: Divine and Secret in every type — the 5 Divine /
Secret fighters, Wish Dragon / Cursed Queen / Ten-Tails, gear rarities
7 and 8 — plus BEAST EGG. No receiver is set by default, so a fresh
config is still not ready. An empty config is legal and sends nothing.

`GET /api/v1/config` returns `{"config": {...}, "ready": true|false}`.
`ready` is true only when at least one receiver is set and at least
one item is selected. It never blocks a PUT. The sender poll payload
carries the same `ready` flag in its `trade` object.

`tradeManifest` matches kind+name against the selection. Selection is
the sole gate: if it is selected, it goes in `have`. A selected item
the sender does not own just produces nothing.

## Who am I — sender or receiver?

`GET /api/v1/whoami?username=X` answers it in one call, so an executor
does not have to combine the config and the sender poll to work out its
role. It is binary: `role` is `receiver` if the username is in the
config (main + extras, or heartbeated as one), otherwise `sender` — no
matter who they are, whether they registered, or whether they exist at
all. A receiver stays a receiver even if it also registers as a sender.
The response also carries `is_receiver`, `is_sender`, the receiver
object with its `assigned_job_id` (when a receiver), the sender object
with its current `batch` (when a sender and registered), and `ready`.

Before this endpoint, the same answer took two calls: `GET /api/v1/config`
(main_receiver + extra_receivers = receivers) and
`GET /api/v1/senders/{username}/poll` (a sender object / batch = sender).

 — 50 least-player servers, checked every minute

Place `127888232241302`. Every minute the backend fetches
`games.roblox.com/v1/games/<place>/servers/Public?sortOrder=Asc&limit=100`,
sorts by player count and keeps the 50 least-player servers in RAM.
A failed fetch keeps the old pool and logs the error.

- `GET /api/v1/servers/pool` — the whole pool: `place_id`, `checked_at`,
  `count`, and each server's `job_id`, `playing`, `max_players`,
  `assigned_to`, `dirty`. A sender/main polls this and decides locally
  whether to hop. `POST /api/v1/servers/refresh` refreshes now.
- Every receiver/main has exactly one stay-on job (`assigned_job_id`).
  The main account is a trader too, so it has one just like any receiver.
  The job a receiver reports in its heartbeat is its stay-on job; if it
  hops to a suggested job, that becomes the new stay-on job.
- Dirty: a server is dirty when 12+ other players are in it — other
  players are everyone except the receiver/main and our senders in its
  current batch. When dirty, the backend only *suggests* a better job
  (`suggested_job_id`, the least-player pool server no other receiver is
  staying on and with fewer than 17 players). It never changes the
  stay-on job while a batch is doing. The sender/main decides locally
  from the pool whether to hop.
- One receiver = one server. A heartbeat that reports a job another
  receiver is already staying on is never pinned to that job, and a
  receiver whose stay-on job (or the job it is actually on) is shared
  with another receiver is in `conflict` — even when the server is not
  dirty. A conflicted receiver is suggested a free server to hop to,
  and two conflicted receivers never get the same suggestion. The
  conflict is reported (not the suggestion) while a batch is doing; the
  suggestion comes on the next heartbeat after the batch finishes.
- The sender poll carries the batch receiver's `servers` object
  (`assigned_job_id`, `dirty`, `conflict`, `suggested_job_id`,
  `pool_count`, `checked_at`) plus `pool_url`.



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
  `Silver Assassin` posted as 1 + 1 is stored and shown as `x2`,
  and `Wish Dragon x1` stays one row. This is what stops the store flooding.
- `POST /api/v1/trackstat/query` — `{"usernames": ["a", "b"]}` → latest
  track + stacked items per requested username, in one call. Accounts never
  asked for are never sent, so the page does not lag with all accounts.
  `GET /api/v1/trackstat?usernames=a,b` does the same for a quick check.
- `tradeable` (account) = at least one item in the latest track is in
  the catalog. Per-item `tradeable` is stored separately, and is also
  "kind+name is in the catalog".
- In RAM, at most 20 tracks per user and 10,000 server polls are kept.

Demo seed (in-memory only, posted through the real stacking path):
`DemoFarmer01` (Silver Assassin x1, Wish Dragon x1, BEAST EGG x3, Divine gear x1)
and `DemoFarmer02` (Cursed Queen x2, Ten-Tails x3, Bald Hero x4).
Type them on `/trackstat` or use “Fill demo accounts”.

## API

```
GET  /api/v1/servers/pool                    # 50 least-player servers, checked every minute
POST /api/v1/servers/refresh                 # refresh the pool now
GET  /api/catalog                          # real catalog + trade rules for the picker
GET  /api/v1/config                          # {"config": {...}, "ready": bool}
PUT  /api/v1/config
POST /api/v1/reset                          # wipe all RAM data, config back to defaults
GET  /api/v1/receivers
POST /api/v1/receivers/heartbeat            {username, job_id, player_count}
GET  /api/v1/receivers/{username}/next-batch
POST /api/v1/receivers/{username}/batches/{id}/start
GET  /api/v1/whoami?username=X               # "am I a sender or a receiver?" -> role: receiver|sender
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
    {"item": "Silver Assassin", "kind": "char", "rarity": 2, "quantity": 1, "value": 100, "tradeable": true},
    {"item": "Silver Assassin", "kind": "char", "rarity": 2, "quantity": 1, "value": 100, "tradeable": true}
  ]}'
curl -s -X POST localhost:3032/api/v1/trackstat/query -H 'Content-Type: application/json' -d '{"usernames": ["DemoFarmer01"]}'
```
