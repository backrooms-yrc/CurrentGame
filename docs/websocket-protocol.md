# CurrentGame Self-Hosted WebSocket & KCP Protocol

- **WebSocket Endpoint**: `ws(s)://<host>/v1/ws`
- **Optional KCP/UDP Relay**: `<host>:3081` (length-prefixed 4-byte BigEndian frames, enabled via `CG_KCP_ADDR`)
- **Serialization**: JSON UTF-8 (`Codec` interface reserved for future MessagePack drop-in)
- **Heartbeat**: Client sends `OP_PING (2)` every **10s**; server drops silent connections after **30s**
- **Auth Handshake**: First frame MUST be `OP_AUTH (1)` within **5s**; server introspects JWT + revocation + bans + game entitlement via Auth service

## Message Envelope

```json
{
  "op": 12,
  "seq": 2,
  "ts": 1734700000000,
  "code": 0,
  "msg": "ok",
  "data": {}
}
```

## OpCode Table

| Op | Name | Direction | Description |
| ---: | --- | --- | --- |
| 1 | `OP_AUTH` | C <-> S | Handshake `{token, game_id}` |
| 2 | `OP_PING` | C -> S | Heartbeat ping |
| 3 | `OP_PONG` | S -> C | Heartbeat pong `{server_ts}` |
| 4 | `OP_FORCE_KICK` | S -> C | Forced disconnect (ban / duplicate login) |
| 10 | `OP_LIST_ROOMS` | C -> S | Query public rooms `{game_id?, mode?, limit?}` |
| 11 | `OP_ROOM_LIST` | S -> C | Array of `RoomSummary` |
| 12 | `OP_CREATE_ROOM` | C -> S | Create room `{name, mode, max_players, is_public, password, properties}` |
| 13 | `OP_JOIN_ROOM` | C -> S | Join room `{room_id, password?}` |
| 14 | `OP_LEAVE_ROOM` | C <-> S | Leave current room |
| 15 | `OP_SET_READY` | C -> S | Toggle ready `{ready: bool}` |
| 16 | `OP_SET_ROOM_PROPS` | C -> S | Host updates room properties |
| 17 | `OP_SET_PLAYER_PROPS` | C -> S | Player updates own properties |
| 18 | `OP_START_GAME` | C -> S | Host starts match (`state="playing"`) |
| 19 | `OP_KICK_PLAYER` | C -> S | Host kicks player `{target_uid}` |
| 20 | `OP_TRANSFER_HOST` | C -> S | Host transfers ownership `{target_uid}` |
| 21 | `OP_MATCHMAKE_JOIN` | C -> S | Queue `{mode, max_players}` |
| 22 | `OP_MATCHMAKE_CANCEL` | C <-> S | Leave matchmaking queue |
| 23 | `OP_MATCHMAKE_FOUND` | S -> C | Room snapshot when match forms |
| 24 | `OP_KCP_TICKET` | C <-> S | Request HMAC ticket for UDP/KCP relay channel |
| 30 | `OP_RELAY_DATA` | C <-> S | Relay `{target: "all"\|"targets"\|"host", target_uids?, channel?, body}` (max 64 KB) |
| 40 | `OP_SERVER_RPC` | C -> S | Invoke validation RPC `{action, payload}` |
| 41 | `OP_SERVER_RPC_RESP` | S -> C | RPC validation result |
| 50 | `OP_ROOM_SNAPSHOT` | S -> C | Full `RoomSnapshot` (`msg`: `created`/`joined`/`room_updated`/`player_updated`) |
| 51 | `OP_PLAYER_JOINED` | S -> C | Peer joined `{room_id, player}` |
| 52 | `OP_PLAYER_LEFT` | S -> C | Peer left `{room_id, uid}` |
| 53 | `OP_PLAYER_READY_CHANGED` | S -> C | Peer ready changed `{room_id, uid, ready}` |
| 54 | `OP_HOST_MIGRATED` | S -> C | Manual or disconnect auto-migration `{room_id, new_host_uid}` |
| 55 | `OP_ROOM_CLOSED` | S -> C | Room closed |
| 56 | `OP_GAME_STARTED` | S -> C | Match started snapshot |
| 99 | `OP_ERROR` | S -> C | Operation error |

## Error Codes

| Code | Meaning |
| ---: | --- |
| 0 | OK |
| 2001 | Unauthorized / invalid or expired token |
| 2002 | Bad request |
| 2003 | Room not found |
| 2004 | Room full |
| 2005 | Wrong room password |
| 2006 | Host permission required |
| 2007 | Already in a room |
| 2008 | Not in a room |
| 2009 | Payload too large (>64 KB) |
| 2011 | Game already started |
| 2012 | Duplicate login kicked |
| 2013 | Banned / force kicked |
| 2014 | Server connection limit reached |

## Host Migration & Topology

- Default topology: **Relay + Room-Host Authority**.
- Players are tracked in deterministic join order; when the host leaves or disconnects (including `OP_FORCE_KICK`), the server promotes the earliest remaining member and broadcasts `OP_HOST_MIGRATED`.

## KCP Handshake

1. Authenticate and join a room over WebSocket.
2. Send `OP_KCP_TICKET (24)` -> receive `{addr, room_id, uid, expires_at, ticket}`.
3. Open KCP session to `addr`, send 4-byte length-prefixed JSON `{"ticket":"..."}`.
4. Send length-prefixed `OP_RELAY_DATA` envelopes over KCP for low-latency forwarding.
