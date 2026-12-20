# Photon Cloud Integration Guide

CurrentGame supports **Photon Cloud** as an independent hot-swappable multiplayer line alongside self-hosted WebSocket/KCP.

## 1. Platform Config Rollout

Administrators configure Photon rules via `POST /v1/admin/photon-configs` (`X-CG-Admin-Key`):

```json
{
  "game_id": "demo_game",
  "channel": "default",
  "min_version": "1.0.0",
  "max_version": "2.0.0",
  "rollout_percent": 50,
  "provider_default": "photon",
  "app_id": "<YOUR_PHOTON_APP_ID>",
  "app_version": "1.0",
  "region": "asia",
  "auth_type": "custom",
  "webhook_secret": "<OPTIONAL_WEBHOOK_SECRET>",
  "enabled": true,
  "priority": 10
}
```

Rollout is deterministic per player: `SHA256(uid + ":" + game_id)[0..4] % 100 < rollout_percent`.

Clients call `GET /v1/multiplayer/config?game_id=&version=&channel=` with `Authorization: Bearer <access_token>`.

## 2. Photon Dashboard: Custom Authentication

In Photon Dashboard -> Application -> Authentication -> Add New Provider (`Custom`):

- **Authentication URL**: `https://game.20110208.xyz/v1/photon/custom-auth`
- **Method**: GET or POST
- **Query/Body parameters sent by client**: `token`, `game_id`

Response contract:
- Success: `{"ResultCode": 1, "UserId": "<uid>", "Nickname": "<nick>", "Data": {...}}`
- Failure: `{"ResultCode": 2, "Message": "<reason>"}`
- Missing token: `{"ResultCode": 3, "Message": "..."}`

## 3. Photon Dashboard: Webhooks (Optional)

Configure BaseUrl `https://game.20110208.xyz/v1/photon/webhook` with custom header `X-CG-Photon-Secret`:
- `/path-create`
- `/path-join`
- `/path-leave`
- `/path-close` (persists match result to `match_results`)
- `/path-game-properties`

## 4. Injecting Proprietary Photon SDKs

Because Exit Games Photon SDKs cannot be redistributed in public repositories:

- **Unity**: Import Photon Realtime / PUN2 into your Unity project, add `CG_PHOTON_REALTIME` to **Scripting Define Symbols**. `CurrentGameBehaviour` automatically switches from `SimulatedPhotonBridge` to `PhotonRealtimeBridge`.
- **Godot 4.x**: Download Photon Realtime C++ SDK locally and compile GDExtension with:
  ```bash
  cmake -S sdk/godot -B build -DCG_WITH_PHOTON_SDK=ON -DPHOTON_SDK_DIR=/path/to/Photon-cpp
  ```
