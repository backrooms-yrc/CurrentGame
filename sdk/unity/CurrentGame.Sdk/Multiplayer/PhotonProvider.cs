using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;

namespace CurrentGame.Sdk.Multiplayer
{
    /// <summary>
    /// Decouples CurrentGame.Sdk.dll from the proprietary Exit Games Photon SDK.
    /// Provide PhotonRealtimeBridge (compiled with CG_PHOTON_REALTIME) in Unity to connect to real Photon Cloud.
    /// </summary>
    public interface IPhotonBridge : IDisposable
    {
        bool IsConnected { get; }
        RoomSnapshot? CurrentRoom { get; }

        event Action? Connected;
        event Action<string>? Disconnected;
        event Action<int, string>? ErrorOccurred;
        event Action<List<RoomSummary>>? RoomListReceived;
        event Action<RoomSnapshot>? RoomJoined;
        event Action<RoomSnapshot>? RoomUpdated;
        event Action<string>? RoomLeft;
        event Action<string>? HostMigrated;
        event Action<RelayMessage>? RelayDataReceived;

        Task ConnectAsync(AuthSession session, PhotonConfig photonConfig, CancellationToken ct);
        Task DisconnectAsync(CancellationToken ct);
        Task ListRoomsAsync(string mode, int limit, CancellationToken ct);
        Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct);
        Task JoinRoomAsync(string roomId, string password, CancellationToken ct);
        Task LeaveRoomAsync(CancellationToken ct);
        Task SetReadyAsync(bool ready, CancellationToken ct);
        Task StartMatchmakingAsync(string mode, int maxPlayers, CancellationToken ct);
        Task CancelMatchmakingAsync(CancellationToken ct);
        Task TransferHostAsync(string targetUid, CancellationToken ct);
        Task SendRelayDataAsync(string bodyJson, string target, IEnumerable<string>? targetUids, string channel, CancellationToken ct);
    }

    /// <summary>
    /// Zero-dependency in-memory bridge used when the proprietary Photon SDK is not imported.
    /// Enables offline testing and hot-switching demos out of the box.
    /// </summary>
    public sealed class SimulatedPhotonBridge : IPhotonBridge
    {
        private readonly MainThreadDispatcher _dispatcher;
        private readonly Dictionary<string, RoomSnapshot> _rooms = new Dictionary<string, RoomSnapshot>();
        private AuthSession? _session;

        public bool IsConnected { get; private set; }
        public RoomSnapshot? CurrentRoom { get; private set; }

        public event Action? Connected;
        public event Action<string>? Disconnected;
        public event Action<int, string>? ErrorOccurred;
        public event Action<List<RoomSummary>>? RoomListReceived;
        public event Action<RoomSnapshot>? RoomJoined;
        public event Action<RoomSnapshot>? RoomUpdated;
        public event Action<string>? RoomLeft;
        public event Action<string>? HostMigrated;
        public event Action<RelayMessage>? RelayDataReceived;

        public SimulatedPhotonBridge(MainThreadDispatcher? dispatcher = null)
        {
            _dispatcher = dispatcher ?? MainThreadDispatcher.Shared;
        }

        public Task ConnectAsync(AuthSession session, PhotonConfig photonConfig, CancellationToken ct)
        {
            _session = session;
            IsConnected = true;
            _dispatcher.Enqueue(() => Connected?.Invoke());
            return Task.CompletedTask;
        }

        public Task DisconnectAsync(CancellationToken ct)
        {
            IsConnected = false;
            CurrentRoom = null;
            _dispatcher.Enqueue(() => Disconnected?.Invoke("simulated_disconnect"));
            return Task.CompletedTask;
        }

        public Task ListRoomsAsync(string mode, int limit, CancellationToken ct)
        {
            var list = new List<RoomSummary>();
            foreach (var r in _rooms.Values)
            {
                if (string.IsNullOrEmpty(mode) || r.Summary.Mode == mode)
                    list.Add(r.Summary);
            }
            _dispatcher.Enqueue(() => RoomListReceived?.Invoke(list));
            return Task.CompletedTask;
        }

        public Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct)
        {
            if (_session == null)
            {
                _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(ErrorCodes.MpUnauthorized, "Not connected"));
                return Task.CompletedTask;
            }
            var roomId = "photon_sim_" + Guid.NewGuid().ToString("N").Substring(0, 8);
            var snap = new RoomSnapshot
            {
                Summary = new RoomSummary
                {
                    RoomId = roomId,
                    GameId = _session.GameId,
                    Name = options.Name,
                    Mode = options.Mode,
                    HostUid = _session.Uid,
                    PlayerCount = 1,
                    MaxPlayers = options.MaxPlayers,
                    IsPublic = options.IsPublic,
                    HasPassword = !string.IsNullOrEmpty(options.Password),
                    State = "waiting"
                },
                Players = new List<PlayerInfo>
                {
                    new PlayerInfo { Uid = _session.Uid, Nickname = _session.User?.Nickname ?? _session.Uid, IsHost = true }
                }
            };
            _rooms[roomId] = snap;
            CurrentRoom = snap;
            _dispatcher.Enqueue(() => RoomJoined?.Invoke(snap));
            return Task.CompletedTask;
        }

        public Task JoinRoomAsync(string roomId, string password, CancellationToken ct)
        {
            if (!_rooms.TryGetValue(roomId, out var snap))
            {
                _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(ErrorCodes.MpRoomNotFound, "Simulated room not found"));
                return Task.CompletedTask;
            }
            CurrentRoom = snap;
            _dispatcher.Enqueue(() => RoomJoined?.Invoke(snap));
            return Task.CompletedTask;
        }

        public Task LeaveRoomAsync(CancellationToken ct)
        {
            var id = CurrentRoom?.Summary.RoomId ?? "";
            CurrentRoom = null;
            _dispatcher.Enqueue(() => RoomLeft?.Invoke(id));
            return Task.CompletedTask;
        }

        public Task SetReadyAsync(bool ready, CancellationToken ct)
        {
            if (CurrentRoom != null && _session != null)
            {
                foreach (var p in CurrentRoom.Players)
                    if (p.Uid == _session.Uid) p.Ready = ready;
                var snap = CurrentRoom;
                _dispatcher.Enqueue(() => RoomUpdated?.Invoke(snap));
            }
            return Task.CompletedTask;
        }

        public Task StartMatchmakingAsync(string mode, int maxPlayers, CancellationToken ct)
            => CreateRoomAsync(new RoomCreateOptions { Name = "PhotonSim_" + mode, Mode = mode, MaxPlayers = maxPlayers }, ct);

        public Task CancelMatchmakingAsync(CancellationToken ct) => Task.CompletedTask;

        public Task TransferHostAsync(string targetUid, CancellationToken ct)
        {
            if (CurrentRoom != null)
            {
                CurrentRoom.Summary.HostUid = targetUid;
                _dispatcher.Enqueue(() => HostMigrated?.Invoke(targetUid));
            }
            return Task.CompletedTask;
        }

        public Task SendRelayDataAsync(string bodyJson, string target, IEnumerable<string>? targetUids, string channel, CancellationToken ct)
        {
            var rm = new RelayMessage
            {
                FromUid = _session?.Uid ?? "sim",
                Channel = channel,
                BodyJson = bodyJson
            };
            _dispatcher.Enqueue(() => RelayDataReceived?.Invoke(rm));
            return Task.CompletedTask;
        }

        public void Dispose() { }
    }

    public sealed class PhotonProvider : IMultiplayerProvider
    {
        private readonly IPhotonBridge _bridge;

        public ProviderKind Kind => ProviderKind.Photon;
        public bool IsConnected => _bridge.IsConnected;
        public RoomSnapshot? CurrentRoom => _bridge.CurrentRoom;

        public event Action? Connected;
        public event Action<string>? Disconnected;
        public event Action<int, string>? ErrorOccurred;
        public event Action<List<RoomSummary>>? RoomListReceived;
        public event Action<RoomSnapshot>? RoomJoined;
        public event Action<RoomSnapshot>? RoomUpdated;
        public event Action<string>? RoomLeft;
        public event Action<PlayerInfo>? PlayerJoined { add { } remove { } }
        public event Action<string>? PlayerLeft { add { } remove { } }
        public event Action<string, bool>? PlayerReadyChanged { add { } remove { } }
        public event Action<string>? HostMigrated;
        public event Action<RoomSnapshot>? MatchFound { add { } remove { } }
        public event Action<RelayMessage>? RelayDataReceived;
        public event Action<int, string>? ForceKicked { add { } remove { } }

        public PhotonProvider(IPhotonBridge? bridge = null)
        {
            _bridge = bridge ?? new SimulatedPhotonBridge();
            _bridge.Connected += () => Connected?.Invoke();
            _bridge.Disconnected += r => Disconnected?.Invoke(r);
            _bridge.ErrorOccurred += (c, m) => ErrorOccurred?.Invoke(c, m);
            _bridge.RoomListReceived += l => RoomListReceived?.Invoke(l);
            _bridge.RoomJoined += s => RoomJoined?.Invoke(s);
            _bridge.RoomUpdated += s => RoomUpdated?.Invoke(s);
            _bridge.RoomLeft += id => RoomLeft?.Invoke(id);
            _bridge.HostMigrated += uid => HostMigrated?.Invoke(uid);
            _bridge.RelayDataReceived += m => RelayDataReceived?.Invoke(m);
        }

        public Task ConnectAsync(AuthSession session, MultiplayerConfig config, CancellationToken ct = default)
            => _bridge.ConnectAsync(session, config.Photon, ct);

        public Task DisconnectAsync(CancellationToken ct = default) => _bridge.DisconnectAsync(ct);
        public Task ListRoomsAsync(string mode = "", int limit = 50, CancellationToken ct = default) => _bridge.ListRoomsAsync(mode, limit, ct);
        public Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct = default) => _bridge.CreateRoomAsync(options, ct);
        public Task JoinRoomAsync(string roomId, string password = "", CancellationToken ct = default) => _bridge.JoinRoomAsync(roomId, password, ct);
        public Task LeaveRoomAsync(CancellationToken ct = default) => _bridge.LeaveRoomAsync(ct);
        public Task SetReadyAsync(bool ready, CancellationToken ct = default) => _bridge.SetReadyAsync(ready, ct);
        public Task StartMatchmakingAsync(string mode = "default", int maxPlayers = 2, CancellationToken ct = default) => _bridge.StartMatchmakingAsync(mode, maxPlayers, ct);
        public Task CancelMatchmakingAsync(CancellationToken ct = default) => _bridge.CancelMatchmakingAsync(ct);
        public Task TransferHostAsync(string targetUid, CancellationToken ct = default) => _bridge.TransferHostAsync(targetUid, ct);
        public Task SendRelayDataAsync(string bodyJson, string target = "all", IEnumerable<string>? targetUids = null, string channel = "", CancellationToken ct = default)
            => _bridge.SendRelayDataAsync(bodyJson, target, targetUids, channel, ct);

        public void Dispose() => _bridge.Dispose();
    }
}
