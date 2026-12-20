using System;
using System.Collections.Generic;
using System.Net.WebSockets;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;

namespace CurrentGame.Sdk.Multiplayer
{
    public sealed class CurrentGameProvider : IMultiplayerProvider
    {
        private readonly MainThreadDispatcher _dispatcher;
        private ClientWebSocket? _ws;
        private CancellationTokenSource? _loopCts;
        private long _seq;
        private AuthSession? _session;
        private MultiplayerConfig? _config;
        private bool _manualDisconnect;

        public ProviderKind Kind => ProviderKind.CurrentGame;
        public bool IsConnected => _ws != null && _ws.State == WebSocketState.Open;
        public RoomSnapshot? CurrentRoom { get; private set; }
        public bool AutoReconnect { get; set; } = true;

        public event Action? Connected;
        public event Action<string>? Disconnected;
        public event Action<int, string>? ErrorOccurred;
        public event Action<List<RoomSummary>>? RoomListReceived;
        public event Action<RoomSnapshot>? RoomJoined;
        public event Action<RoomSnapshot>? RoomUpdated;
        public event Action<string>? RoomLeft;
        public event Action<PlayerInfo>? PlayerJoined;
        public event Action<string>? PlayerLeft;
        public event Action<string, bool>? PlayerReadyChanged;
        public event Action<string>? HostMigrated;
        public event Action<RoomSnapshot>? MatchFound;
        public event Action<RelayMessage>? RelayDataReceived;
        public event Action<int, string>? ForceKicked;

        public CurrentGameProvider(MainThreadDispatcher? dispatcher = null)
        {
            _dispatcher = dispatcher ?? MainThreadDispatcher.Shared;
        }

        public async Task ConnectAsync(AuthSession session, MultiplayerConfig config, CancellationToken ct = default)
        {
            _session = session ?? throw new ArgumentNullException(nameof(session));
            _config = config ?? throw new ArgumentNullException(nameof(config));
            _manualDisconnect = false;

            await ConnectInternalAsync(ct).ConfigureAwait(false);
        }

        private async Task ConnectInternalAsync(CancellationToken ct)
        {
            if (_session == null || _config == null) return;
            await CloseSocketAsync().ConfigureAwait(false);

            _ws = new ClientWebSocket();
            await _ws.ConnectAsync(new Uri(_config.SelfHosted.WsUrl), ct).ConfigureAwait(false);

            _loopCts = new CancellationTokenSource();
            var authAck = new TaskCompletionSource<bool>(TaskCreationOptions.RunContinuationsAsynchronously);

            _ = Task.Run(() => ReceiveLoopAsync(_ws, _loopCts.Token, authAck));

            await SendEnvelopeAsync(OpCodes.Auth, new Dictionary<string, object?>
            {
                ["token"] = _session.AccessToken,
                ["game_id"] = _session.GameId
            }, ct).ConfigureAwait(false);

            using var timeoutCts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            timeoutCts.CancelAfter(TimeSpan.FromSeconds(8));
            using (timeoutCts.Token.Register(() => authAck.TrySetException(new TimeoutException("OP_AUTH timed out"))))
            {
                await authAck.Task.ConfigureAwait(false);
            }

            int hbSec = Math.Max(5, _config.SelfHosted.HeartbeatInterval);
            _ = Task.Run(() => HeartbeatLoopAsync(hbSec, _loopCts.Token));
        }

        public async Task DisconnectAsync(CancellationToken ct = default)
        {
            _manualDisconnect = true;
            await CloseSocketAsync().ConfigureAwait(false);
            CurrentRoom = null;
            _dispatcher.Enqueue(() => Disconnected?.Invoke("manual"));
        }

        public Task ListRoomsAsync(string mode = "", int limit = 50, CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.ListRooms, new Dictionary<string, object?> { ["mode"] = mode, ["limit"] = limit }, ct);

        public Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.CreateRoom, new Dictionary<string, object?>
            {
                ["name"] = options.Name,
                ["mode"] = options.Mode,
                ["max_players"] = options.MaxPlayers,
                ["is_public"] = options.IsPublic,
                ["password"] = options.Password,
                ["properties"] = options.Properties
            }, ct);

        public Task JoinRoomAsync(string roomId, string password = "", CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.JoinRoom, new Dictionary<string, object?>
            {
                ["room_id"] = roomId,
                ["password"] = password
            }, ct);

        public Task LeaveRoomAsync(CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.LeaveRoom, new Dictionary<string, object?>(), ct);

        public Task SetReadyAsync(bool ready, CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.SetReady, new Dictionary<string, object?> { ["ready"] = ready }, ct);

        public Task StartMatchmakingAsync(string mode = "default", int maxPlayers = 2, CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.MatchmakeJoin, new Dictionary<string, object?> { ["mode"] = mode, ["max_players"] = maxPlayers }, ct);

        public Task CancelMatchmakingAsync(CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.MatchmakeCancel, new Dictionary<string, object?>(), ct);

        public Task TransferHostAsync(string targetUid, CancellationToken ct = default)
            => SendEnvelopeAsync(OpCodes.TransferHost, new Dictionary<string, object?> { ["target_uid"] = targetUid }, ct);

        public Task SendRelayDataAsync(string bodyJson, string target = "all", IEnumerable<string>? targetUids = null, string channel = "", CancellationToken ct = default)
        {
            object? parsedBody = MiniJson.Deserialize(bodyJson) ?? bodyJson;
            var payload = new Dictionary<string, object?>
            {
                ["target"] = target,
                ["channel"] = channel,
                ["reliable"] = true,
                ["body"] = parsedBody
            };
            if (targetUids != null)
            {
                payload["target_uids"] = new List<string>(targetUids);
            }
            return SendEnvelopeAsync(OpCodes.RelayData, payload, ct);
        }

        private async Task SendEnvelopeAsync(int op, object? data, CancellationToken ct)
        {
            if (_ws == null || _ws.State != WebSocketState.Open)
                throw new InvalidOperationException("WebSocket is not connected");
            var env = new Dictionary<string, object?>
            {
                ["op"] = op,
                ["seq"] = Interlocked.Increment(ref _seq),
                ["ts"] = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds(),
                ["data"] = data
            };
            var bytes = Encoding.UTF8.GetBytes(MiniJson.Serialize(env));
            await _ws.SendAsync(new ArraySegment<byte>(bytes), WebSocketMessageType.Text, true, ct).ConfigureAwait(false);
        }

        private async Task HeartbeatLoopAsync(int intervalSec, CancellationToken ct)
        {
            while (!ct.IsCancellationRequested && IsConnected)
            {
                try
                {
                    await Task.Delay(TimeSpan.FromSeconds(intervalSec), ct).ConfigureAwait(false);
                    if (IsConnected)
                        await SendEnvelopeAsync(OpCodes.Ping, null, ct).ConfigureAwait(false);
                }
                catch
                {
                    break;
                }
            }
        }

        private async Task ReceiveLoopAsync(ClientWebSocket ws, CancellationToken ct, TaskCompletionSource<bool> authAck)
        {
            var buf = new byte[16 * 1024];
            var sb = new StringBuilder();
            string closeReason = "closed";
            try
            {
                while (!ct.IsCancellationRequested && ws.State == WebSocketState.Open)
                {
                    sb.Clear();
                    WebSocketReceiveResult result;
                    do
                    {
                        result = await ws.ReceiveAsync(new ArraySegment<byte>(buf), ct).ConfigureAwait(false);
                        if (result.MessageType == WebSocketMessageType.Close)
                        {
                            closeReason = result.CloseStatusDescription ?? "remote_close";
                            return;
                        }
                        sb.Append(Encoding.UTF8.GetString(buf, 0, result.Count));
                    } while (!result.EndOfMessage);

                    DispatchMessage(sb.ToString(), authAck);
                }
            }
            catch (Exception ex)
            {
                closeReason = ex.Message;
                authAck.TrySetException(ex);
            }
            finally
            {
                if (!authAck.Task.IsCompleted)
                    authAck.TrySetException(new CurrentGameException(ErrorCodes.MpUnauthorized, closeReason));

                if (!_manualDisconnect)
                {
                    _dispatcher.Enqueue(() => Disconnected?.Invoke(closeReason));
                    if (AutoReconnect && _session != null && _config != null)
                        _ = Task.Run(() => TryReconnectAsync());
                }
            }
        }

        private async Task TryReconnectAsync()
        {
            for (int attempt = 1; attempt <= 3; attempt++)
            {
                if (_manualDisconnect) return;
                await Task.Delay(TimeSpan.FromSeconds(Math.Pow(2, attempt))).ConfigureAwait(false);
                try
                {
                    await ConnectInternalAsync(CancellationToken.None).ConfigureAwait(false);
                    return;
                }
                catch { }
            }
        }

        private void DispatchMessage(string json, TaskCompletionSource<bool> authAck)
        {
            var env = MiniJson.DeserializeObject(json);
            if (env == null) return;
            int op = MiniJson.GetInt(env, "op");
            int code = MiniJson.GetInt(env, "code");
            string msg = MiniJson.GetString(env, "msg");
            env.TryGetValue("data", out var rawData);

            switch (op)
            {
                case OpCodes.Auth:
                    if (code == 0)
                    {
                        authAck.TrySetResult(true);
                        _dispatcher.Enqueue(() => Connected?.Invoke());
                    }
                    else
                    {
                        authAck.TrySetException(new CurrentGameException(code, msg));
                    }
                    break;
                case OpCodes.Pong:
                    break;
                case OpCodes.ForceKick:
                    _manualDisconnect = true;
                    _dispatcher.Enqueue(() => ForceKicked?.Invoke(code, msg));
                    break;
                case OpCodes.RoomList:
                    var list = ParseRoomList(rawData as List<object?>);
                    _dispatcher.Enqueue(() => RoomListReceived?.Invoke(list));
                    break;
                case OpCodes.RoomSnapshot:
                    var snap = ParseRoomSnapshot(rawData as Dictionary<string, object?>);
                    bool wasNull = CurrentRoom == null || CurrentRoom.Summary.RoomId != snap.Summary.RoomId;
                    CurrentRoom = snap;
                    if (wasNull && msg == "created" || msg == "joined")
                        _dispatcher.Enqueue(() => RoomJoined?.Invoke(snap));
                    else
                        _dispatcher.Enqueue(() => RoomUpdated?.Invoke(snap));
                    break;
                case OpCodes.MatchmakeFound:
                    var mmSnap = ParseRoomSnapshot(rawData as Dictionary<string, object?>);
                    CurrentRoom = mmSnap;
                    _dispatcher.Enqueue(() => MatchFound?.Invoke(mmSnap));
                    break;
                case OpCodes.LeaveRoom:
                    var leftId = MiniJson.GetString(rawData as Dictionary<string, object?>, "room_id");
                    CurrentRoom = null;
                    _dispatcher.Enqueue(() => RoomLeft?.Invoke(leftId));
                    break;
                case OpCodes.PlayerJoined:
                    var pjDict = rawData as Dictionary<string, object?>;
                    var player = ParsePlayer(MiniJson.GetDict(pjDict, "player"));
                    _dispatcher.Enqueue(() => PlayerJoined?.Invoke(player));
                    break;
                case OpCodes.PlayerLeft:
                    var plUid = MiniJson.GetString(rawData as Dictionary<string, object?>, "uid");
                    _dispatcher.Enqueue(() => PlayerLeft?.Invoke(plUid));
                    break;
                case OpCodes.PlayerReadyChanged:
                    var prDict = rawData as Dictionary<string, object?>;
                    var prUid = MiniJson.GetString(prDict, "uid");
                    var prReady = MiniJson.GetBool(prDict, "ready");
                    _dispatcher.Enqueue(() => PlayerReadyChanged?.Invoke(prUid, prReady));
                    break;
                case OpCodes.HostMigrated:
                    var newHost = MiniJson.GetString(rawData as Dictionary<string, object?>, "new_host_uid");
                    if (CurrentRoom != null) CurrentRoom.Summary.HostUid = newHost;
                    _dispatcher.Enqueue(() => HostMigrated?.Invoke(newHost));
                    break;
                case OpCodes.RelayData:
                    var rd = rawData as Dictionary<string, object?>;
                    object? body = null;
                    rd?.TryGetValue("body", out body);
                    var rm = new RelayMessage
                    {
                        FromUid = MiniJson.GetString(rd, "from_uid"),
                        Channel = MiniJson.GetString(rd, "channel"),
                        BodyJson = MiniJson.Serialize(body)
                    };
                    _dispatcher.Enqueue(() => RelayDataReceived?.Invoke(rm));
                    break;
                case OpCodes.Error:
                    if (!authAck.Task.IsCompleted)
                        authAck.TrySetException(new CurrentGameException(code, msg));
                    _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(code, msg));
                    break;
            }
        }

        private static List<RoomSummary> ParseRoomList(List<object?>? list)
        {
            var res = new List<RoomSummary>();
            if (list == null) return res;
            foreach (var item in list)
            {
                if (item is Dictionary<string, object?> d)
                    res.Add(ParseRoomSummary(d));
            }
            return res;
        }

        private static RoomSummary ParseRoomSummary(Dictionary<string, object?>? d)
        {
            return new RoomSummary
            {
                RoomId = MiniJson.GetString(d, "room_id"),
                GameId = MiniJson.GetString(d, "game_id"),
                Name = MiniJson.GetString(d, "name"),
                Mode = MiniJson.GetString(d, "mode"),
                HostUid = MiniJson.GetString(d, "host_uid"),
                PlayerCount = MiniJson.GetInt(d, "player_count"),
                MaxPlayers = MiniJson.GetInt(d, "max_players"),
                HasPassword = MiniJson.GetBool(d, "has_password"),
                IsPublic = MiniJson.GetBool(d, "is_public"),
                State = MiniJson.GetString(d, "state", "waiting"),
                Properties = MiniJson.GetStringMap(d, "properties")
            };
        }

        private static PlayerInfo ParsePlayer(Dictionary<string, object?>? d)
        {
            return new PlayerInfo
            {
                Uid = MiniJson.GetString(d, "uid"),
                Nickname = MiniJson.GetString(d, "nickname"),
                Level = MiniJson.GetInt(d, "level", 1),
                Ready = MiniJson.GetBool(d, "ready"),
                IsHost = MiniJson.GetBool(d, "is_host"),
                Properties = MiniJson.GetStringMap(d, "properties")
            };
        }

        private static RoomSnapshot ParseRoomSnapshot(Dictionary<string, object?>? d)
        {
            var snap = new RoomSnapshot
            {
                Summary = ParseRoomSummary(d)
            };
            var players = MiniJson.GetList(d, "players");
            if (players != null)
            {
                foreach (var item in players)
                {
                    if (item is Dictionary<string, object?> pd)
                        snap.Players.Add(ParsePlayer(pd));
                }
            }
            return snap;
        }

        private async Task CloseSocketAsync()
        {
            _loopCts?.Cancel();
            if (_ws != null)
            {
                try
                {
                    if (_ws.State == WebSocketState.Open)
                        await _ws.CloseAsync(WebSocketCloseStatus.NormalClosure, "bye", CancellationToken.None).ConfigureAwait(false);
                }
                catch { }
                _ws.Dispose();
                _ws = null;
            }
            _loopCts?.Dispose();
            _loopCts = null;
        }

        public void Dispose()
        {
            _manualDisconnect = true;
            CloseSocketAsync().GetAwaiter().GetResult();
        }
    }
}
