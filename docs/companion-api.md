# Read-only companion API

These additions target the **Go server's `dev` branch**. They extend the existing
presence-key API; legacy clients and presence-only keys continue to work. A
companion requests data from the server with ordinary HTTP requests. There is no
server-to-companion callback, incoming companion port or new WebSocket protocol.
Both `/presence/...` and `/api/presence/...` work with the existing router/proxy.

## Authentication and explicit history consent

Use the account/profile's normal login bearer token to manage keys:

| Request | Purpose |
| --- | --- |
| `POST /presence/keys` with `{"name":"Companion"}` | Create a presence-only key; token returned once |
| `POST /presence/keys` with `{"name":"History export","scopes":["presence:read","history:read"]}` | Explicitly authorize saved watch-history reading at creation |
| `GET /presence/keys` | List owned metadata and grants, never full tokens |
| `PUT /presence/keys/{id}` with `{"scopes":["presence:read","history:read"]}` | Explicitly enable history for an existing owned key |
| `PUT /presence/keys/{id}` with `{"scopes":["presence:read"]}` | Revoke history while keeping current-playback access |
| `DELETE /presence/keys/{id}` | Revoke the entire key |

Only the owning account/profile can change a key. Guests cannot create keys.
Presence keys cannot manage grants, write playback/history, delete records or
access JWT-only account APIs. Unknown scopes are rejected. The existing limit of
ten keys is enforced even for concurrent creation. `scope: "presence:read"` is
retained in metadata for old clients; new clients use the complete `scopes` array.
Existing keys are **never** granted history automatically. Permission changes and
revocation take effect on the next request, including requests to another server
process. Suspended/deleted accounts cannot use their presence keys.

The companion uses the one-time `ttp1_...` bearer token only in the Authorization
header. Do not put keys in URLs, scripts committed to Git, screenshots or logs.
All companion responses, including authentication/scope errors, use `no-store`.
The server stores only a SHA-256 hash of each presence token.

## Stable identity

`GET /presence/identity` requires `presence:read` and returns:

```json
{
  "instanceId": "12345678-1234-4234-8234-123456789abc",
  "accountId": "87654321-4321-4321-8321-cba987654321",
  "scopes": ["presence:read"]
}
```

Compare **both** IDs before continuing an existing local statistics profile.
`accountId` is the exact user/profile owning the key; switching to another profile
changes it. Names, email addresses and login tokens are not returned. Key rotation
and changing the instance URL preserve identity when the database/profile stay
the same. A newly initialized database gets a new random `instanceId`. The ID is
stored in the singleton `go_instance_identity` table and survives container/server
restarts and schema upgrades. The generic `TYPE_TYPE_INSTANCE_ID` push label is
unchanged and is deliberately not used as a unique identity.

A database backup/restore preserves this identity. If a database copy becomes an
independent instance, an administrator must deliberately assign the copy a new ID:

```sql
UPDATE go_instance_identity SET instance_id = gen_random_uuid()::text WHERE id = 1;
```

That change requires explicit source/profile confirmation in any consumer.
There is no unprivileged HTTP endpoint to change the database identity.

## Current playback and channel identity

`GET /presence/now-playing` still returns `active`, `nowPlaying`, `retryAfterMs`
and `serverTimeMs`, and now also returns `instanceId` and `accountId`, even when
inactive. `nowPlaying` adds these nullable properties:

| Property | Meaning |
| --- | --- |
| `channelUrl` | Canonical channel URL, without query/fragment/userinfo |
| `channelId` | Provider-native ID when reported or obtainable from an unambiguous channel URL |
| `isLive` | Client-reported live status; `null` means unknown |
| `playbackSpeed` | Client-reported speed multiplier, greater than 0 and at most 16; `null` means unknown |

An older client can still get channel identity when its saved history has a
channel URL for the **same current video and account**. Channel names are never
used for matching: unrelated channels may share a name. Recognized URL IDs include
YouTube `/channel/UC...`, Bilibili numeric user IDs and NicoNico user/channel IDs.
YouTube handles and Twitch logins can change; they are not returned as immutable
provider IDs. A client may supply Twitch's actual numeric broadcaster ID. Unknown
IDs remain `null`; consumers should fall back to `channelUrl`, rather than grouping
unrelated channels by display name. Provider-native IDs should be interpreted with
their provider/URL, not as globally unique numbers across services.

Presence is available only for fresh, actual playback reports and expires after
two minutes. It is not inferred from extraction, preloading, channel browsing or
a list of live streams. Absence of a known duration is not proof of live playback.
Playback presence remains in memory and becomes inactive on a server restart;
it is not reconstructed from history. Admin session tracking need not be enabled.

## Player requests and Twitch follow-up

The existing player requests remain authenticated with the normal login token:

- `POST /sessions/playback/start`: `videoUrl` and `title` required.
- `POST /sessions/playback/progress`: refresh at least every 15–30 seconds.
- `POST /sessions/playback/stop`: same device/client identity as start.

The optional `channelUrl`, `channelId`, `isLive` and `playbackSpeed` fields are now
accepted by start/progress. All existing fields remain supported. Example with
synthetic data only:

```json
{
  "clientName": "Example player",
  "deviceId": "example-tv",
  "videoUrl": "https://www.twitch.tv/example_channel",
  "title": "Example live stream",
  "channelName": "Example channel",
  "channelUrl": "https://www.twitch.tv/example_channel",
  "channelId": "123456789",
  "isLive": true,
  "playbackSpeed": 1,
  "positionMs": 0,
  "durationMs": null,
  "paused": false
}
```

Partial progress keeps metadata only for the same device and video within the
presence TTL. A new start or video change resets old metadata; explicit false/1
values update live status/speed correctly. A stop from another device does not
clear the current device's presence. The latest actual playback report still wins
when multiple devices play simultaneously. Sending `null` or omitting optional
metadata on progress retains its previous value; start resets unknowns to `null`.

**A server-only change cannot make a client report playback it currently skips.**
The inspected Android DTO lacks the four new fields. The inspected TV
`RemotePresence.playbackStart` rejects videos with non-positive duration, which
includes live streams, and its payload also lacks the new fields. The follow-up
in those client repositories must remove the live-reporting exclusion and send
the actual player state/channel information through these existing requests.
The server now accepts and returns that data; neither Android nor TV is modified
by this server branch. Metadata extraction alone cannot determine playback speed.

## Export all saved watch history

`GET /presence/history?limit=100` requires **`history:read`**. A presence-only key
receives HTTP 403 with code `presence_scope_required`; an invalid/revoked key
receives HTTP 401. Database failures produce HTTP 500, not a false token error.

The response contains `items`, `nextCursor`, `snapshotAt`, `instanceId` and
`accountId`. Fetch subsequent pages with `?limit=100&cursor=...` until `nextCursor`
is `null`. `limit` is 1–1000; cursors are opaque, URL-encoded and bound to the
account/profile. Ordering is descending `watchedAt`, then descending `id`; equal
timestamps are not skipped. Pages retain their initial upper timestamp bound, so
newer playback does not shift offsets. Deletion or backdated imports during a scan
are not an immutable snapshot; run another export after imports finish if needed.

Each item includes the existing history fields plus nullable `channelId`:
`id`, `url`, `title`, `thumbnail`, `channelName`, `channelUrl`, `channelAvatar`,
`duration`, `progress`, `watchedAt`. Duration/progress use **seconds**, as in the
existing history API. Playback position/duration and `watchedAt` use milliseconds.
Progress includes the greater saved playback position. Records keep their original
IDs and timestamps, including repeated views. The endpoint does not fetch remote
metadata, change history, create observations or imply a video was completed.
Deleted history and playback never recorded by a client cannot be recovered.

## Migration and validation

The normal server startup migration adds `presence_keys.history_read NOT NULL
DEFAULT FALSE`, creates the database identity and adds an index for looking up
current channel metadata. No keys, users or history are deleted/replaced. Back up
the PostgreSQL database before a deployment, as for any schema update. No extra
mount or service is required. The Kotlin server ignores these additive columns
and the Go-only identity table; only this Go fork exposes the new endpoints.

The OpenAPI additions are in `api/openapi/paths/presence.yaml` and
`api/openapi/paths/session-playback.yaml`. New regression tests cover owner-only
grants, consent/revocation, immutable account identity across key rotation,
restart/migration persistence, concurrent key limits, cross-account isolation,
keyset paging, metadata/pause/speed retention, stale playback and account deletion.
The workflow `.github/workflows/test.yml` supplies disposable PostgreSQL/Redis,
runs vet and race tests, and compiles static amd64/arm64 binaries. For local checks:

```sh
# Use only disposable test services; integration tests create/drop test databases.
export TEST_DATABASE_URL='postgres://postgres@127.0.0.1:5432/typetype_test?sslmode=disable'
export TEST_DRAGONFLY_URL='redis://127.0.0.1:6379'
go vet ./...
go test -race -count=1 ./...
```

The database role needs `CREATEDB` for the isolated migration tests. If the test
service variables are absent, integration tests explicitly skip; passing unit
tests alone is not evidence that migrations or real client playback were tested.
All test accounts, video titles and keys are synthetic. Real Android/TV Twitch
playback and the companion's consumption of these new fields remain integration
checks after client updates and deployment.
