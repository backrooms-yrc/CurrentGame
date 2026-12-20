# CurrentGame

Lightweight Steam-like game platform backend and hot-swappable dual-line multiplayer SDKs for **Unity** (`.NET Standard 2.1` IL2CPP DLL) and **Godot 4.x** (C++17 GDExtension for GDScript, zero Mono dependency).

## Highlights

- **Auth & Anti-Cheat Platform (`server/`)** — Go 1.23 + pure-Go SQLite (WAL):
  - Password registration/login (Argon2id), guest device login, pluggable OAuth2 (including optional **CurrentStation** passport adapter).
  - JWT AccessToken (2h) + rotating RefreshToken (30d, reuse detection & family revocation) + instant AccessToken `jti` revocation.
  - Per-request **HMAC-SHA256 + timestamp (±300s) + nonce replay guard**.
  - Game ownership entitlements (`open` / `license_required`), UID/device/IP ban checks, basic player profile, and extensible server validation RPC (`damage_check`, `currency_deduct`, `match_report`).
- **Dual-Line Multiplayer (Hot-Swappable via `IMultiplayerProvider`)**:
  - **Self-Hosted (`CurrentGameProvider`)**: WebSocket room lobby & relay server (rooms, password rooms, room list, ready states, custom properties, host kick, manual & automatic disconnect host migration, queued matchmaking, heartbeat 10s / timeout 30s, force-kick on ban/duplicate login) with optional **KCP/UDP** low-latency relay channel. Always introspects JWT + entitlement + bans through the auth service.
  - **Photon Cloud (`PhotonProvider`)**: Platform configuration endpoint with version/channel/deterministic-rollout targeting, **Custom Authentication** callback endpoint, and **Webhook** event sink. Official closed-source Photon SDKs are never committed; both Unity and Godot SDKs compile out-of-the-box with a simulated bridge and support drop-in real SDK compilation.
- **Deploy Topologies**:
  - Single-binary lightweight mode (`cmd/cg-server`) ideal for 2 vCPU / 2 GiB RAM servers.
  - Split microservice mode (`cmd/cg-auth` + `cmd/cg-multiplayer`).

## Repository Layout

```text
server/                 Go 1.23 backend (Auth, Multiplayer WS/KCP, Photon API)
sdk/unity/              Unity C# SDK (.NET Standard 2.1, zero external deps, IL2CPP safe) + xUnit tests
sdk/godot/              Godot 4.x C++17 GDExtension + CMake + CTest
demos/unity-demo/       Minimal Unity sample project
demos/godot-demo/       Minimal Godot 4.x GDScript sample project
docs/                   OpenAPI 3.1, WS/KCP protocol, Photon guide, SDK & operations docs
deploy/                 systemd unit, env template, Nginx WSS reverse-proxy template
tools/                  .unitypackage packer & Python stdlib E2E smoke test
.github/workflows/      CI for Go server, Unity SDK/.unitypackage, and 4-platform Godot GDExtension
```

## CI Artifacts

All builds run on GitHub Actions CI:

- **Server (`server.yml`)**: `cg-server` Linux amd64 static binary + `SHA256SUMS`
- **Unity SDK (`unity-sdk.yml`)**: `CurrentGame.Sdk.dll` (`netstandard2.1`), `CurrentGame-Unity-SDK.unitypackage`, `CurrentGame-Unity-SDK.zip`
- **Godot 4.x GDExtension (`godot-gdextension.yml`)**: `CurrentGame-Godot-GDExtension-addons.zip` (Windows x64 `.dll`, Android `arm64-v8a` & `x86_64` `.so`, macOS universal `.dylib`, Linux x64 `.so`)

## Security Notice

Never commit `.env`, SQLite databases, `app_secret`, `jwt_secret`, `admin_key`, TLS keys, or proprietary Photon SDK archives. Copy `deploy/currentgame.env.example` to a protected path (e.g. `/etc/currentgame/currentgame.env`, `chmod 600`) for deployment.

## Documentation

- [OpenAPI 3.1 Specification](docs/openapi.yaml) (also served at `/docs` and `/openapi.yaml`)
- [WebSocket & KCP Protocol](docs/websocket-protocol.md)
- [Photon Integration Guide](docs/photon-integration.md)
- [Unity SDK Guide](docs/sdk-unity.md)
- [Godot 4.x GDExtension Guide](docs/sdk-godot.md)
- [Operations, Capacity & Troubleshooting](docs/operations-and-capacity.md)

## License

MIT — see [LICENSE](LICENSE). Proprietary Photon SDKs are external and governed by Exit Games licensing.
