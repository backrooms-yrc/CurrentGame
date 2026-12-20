# Operations, Capacity & Troubleshooting

## Test Environment

- **Public Domain (via Baota Nginx)**: `https://game.20110208.xyz` (`wss://game.20110208.xyz/v1/ws`)
- **Local Loopback**: `http://127.0.0.1:3080`
- **Optional KCP/UDP Relay**: port `3081/udp`
- **Swagger UI**: `/docs` | **OpenAPI Spec**: `/openapi.yaml` | **Health**: `/healthz`
- **Protected Runtime Config (never committed)**: `/etc/currentgame/currentgame.env` (`chmod 600`)
- **Demo Game ID**: `demo_game` (obtain `CG_SEED_DEMO_SECRET` from `/etc/currentgame/currentgame.env` on the host)

## 2 vCPU / 2 GiB RAM Capacity Estimate

| Metric | Safe Operating Envelope | Notes |
| --- | ---: | --- |
| Binary RSS (idle) | ~18–30 MB | Pure Go + SQLite WAL |
| Concurrent WS connections | 1,000–2,000 | Default hard cap `CG_MAX_WS_CONNECTIONS=2000` |
| Active rooms (4 players, 10 Hz relay) | ~150–300 rooms | Bounded 128-msg send queue per session |
| Auth HTTP QPS | ~60–120 req/s | Argon2id tuned to 16 MiB / t=2 / p=1 |
| SQLite DB growth | ~1 KB / user | WAL mode, single writer pool prevents `SQLITE_BUSY` |

For higher scale, deploy `cmd/cg-auth` and `cmd/cg-multiplayer` separately with `CG_AUTH_SERVICE_URL`.

## Structured Logs & Troubleshooting

Service logs are emitted as JSON lines to stdout/journald:

```bash
journalctl -u currentgame.service -n 100 --no-pager
systemctl status currentgame.service --no-pager
```

Common issues:
- **`1010 timestamp invalid`**: Client clock differs by >300s from server. Call `GET /v1/meta/time` first.
- **`1008 replay detected`**: Same `X-CG-Nonce` reused within 10 minutes. Generate a fresh nonce per request.
- **`1009 HMAC mismatch`**: Check canonical string order `METHOD\nPATH_WITH_QUERY\nTS\nNONCE\nSHA256_HEX(BODY)` and verify `app_secret`.
- **WS closes immediately**: First frame must be `OP_AUTH (1)` within 5s with a valid non-revoked JWT matching `game_id`.
- **Ban not kicking player**: Ensure ban target includes `uid`; check `kicked_sessions` in `POST /v1/admin/bans` response.
