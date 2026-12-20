using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;

namespace CurrentGame.Sdk.Multiplayer
{
    public interface IMultiplayerProvider : IDisposable
    {
        ProviderKind Kind { get; }
        bool IsConnected { get; }
        RoomSnapshot? CurrentRoom { get; }

        event Action? Connected;
        event Action<string>? Disconnected;
        event Action<int, string>? ErrorOccurred;
        event Action<List<RoomSummary>>? RoomListReceived;
        event Action<RoomSnapshot>? RoomJoined;
        event Action<RoomSnapshot>? RoomUpdated;
        event Action<string>? RoomLeft;
        event Action<PlayerInfo>? PlayerJoined;
        event Action<string>? PlayerLeft;
        event Action<string, bool>? PlayerReadyChanged;
        event Action<string>? HostMigrated;
        event Action<RoomSnapshot>? MatchFound;
        event Action<RelayMessage>? RelayDataReceived;
        event Action<int, string>? ForceKicked;

        Task ConnectAsync(AuthSession session, MultiplayerConfig config, CancellationToken ct = default);
        Task DisconnectAsync(CancellationToken ct = default);
        Task ListRoomsAsync(string mode = "", int limit = 50, CancellationToken ct = default);
        Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct = default);
        Task JoinRoomAsync(string roomId, string password = "", CancellationToken ct = default);
        Task LeaveRoomAsync(CancellationToken ct = default);
        Task SetReadyAsync(bool ready, CancellationToken ct = default);
        Task StartMatchmakingAsync(string mode = "default", int maxPlayers = 2, CancellationToken ct = default);
        Task CancelMatchmakingAsync(CancellationToken ct = default);
        Task TransferHostAsync(string targetUid, CancellationToken ct = default);
        Task SendRelayDataAsync(string bodyJson, string target = "all", IEnumerable<string>? targetUids = null, string channel = "", CancellationToken ct = default);
    }
}
