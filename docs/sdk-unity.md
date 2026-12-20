# Unity SDK Guide (.NET Standard 2.1 / IL2CPP)

## Installation

1. Download `CurrentGame-Unity-SDK.unitypackage` from GitHub Actions (`unity-sdk.yml`) or copy `CurrentGame.Sdk.dll` + `sdk/unity/UnityPackage/Runtime/*` into your Unity project's `Assets/`.
2. Compatible with Unity 2021.3+, 2022.3+, and Unity 6 (Mono and IL2CPP AOT).
3. Zero external NuGet dependencies; `link.xml` preserves all SDK classes under Managed Stripping.

## Quick Start

Attach `CurrentGameBehaviour` to a scene object and configure `baseUrl`, `gameId`, and `appSecret`:

```csharp
var sdk = CurrentGameBehaviour.Instance;
var session = await sdk.Client.LoginGuestAsync(SystemInfo.deviceUniqueIdentifier);
var config = await sdk.Client.GetMultiplayerConfigAsync();

// Connect to self-hosted server
var mp = await sdk.Multiplayer.SwitchProviderAsync(ProviderKind.CurrentGame, config);
mp.RelayDataReceived += msg => Debug.Log($"{msg.FromUid}: {msg.BodyJson}");
await mp.CreateRoomAsync(new RoomCreateOptions { Name = "Test", MaxPlayers = 4 });

// Hot-switch to Photon at runtime
await sdk.Multiplayer.SwitchProviderAsync(ProviderKind.Photon, config);
```

## Offline Testing

Set `useOfflineConfig = true` in the `CurrentGameBehaviour` Inspector and fill `offlineWsUrl` / `offlinePhotonAppId` to bypass server config fetch during local development.
