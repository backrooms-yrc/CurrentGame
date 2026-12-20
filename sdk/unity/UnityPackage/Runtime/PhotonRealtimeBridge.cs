#if CG_PHOTON_REALTIME
using System;
using System.Collections.Generic;
using System.Threading;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;
using CurrentGame.Sdk.Multiplayer;
using ExitGames.Client.Photon;
using Photon.Realtime;

namespace CurrentGame.Unity
{
    /// <summary>
    /// Official Photon Realtime adapter. Import Photon Realtime SDK and define CG_PHOTON_REALTIME to activate.
    /// </summary>
    public sealed class PhotonRealtimeBridge : IPhotonBridge, IConnectionCallbacks, IMatchmakingCallbacks, ILobbyCallbacks, IOnEventCallback
    {
        private const byte RelayEventCode = 1;
        private readonly MainThreadDispatcher _dispatcher;
        private readonly LoadBalancingClient _client;
        private CancellationTokenSource _serviceCts;

        public bool IsConnected => _client.IsConnectedAndReady;
        public RoomSnapshot CurrentRoom { get; private set; }

        public event Action Connected;
        public event Action<string> Disconnected;
        public event Action<int, string> ErrorOccurred;
        public event Action<List<RoomSummary>> RoomListReceived;
        public event Action<RoomSnapshot> RoomJoined;
        public event Action<RoomSnapshot> RoomUpdated;
        public event Action<string> RoomLeft;
        public event Action<string> HostMigrated;
        public event Action<RelayMessage> RelayDataReceived;

        public PhotonRealtimeBridge(MainThreadDispatcher dispatcher)
        {
            _dispatcher = dispatcher;
            _client = new LoadBalancingClient();
            _client.AddCallbackTarget(this);
        }

        public Task ConnectAsync(AuthSession session, PhotonConfig photonConfig, CancellationToken ct)
        {
            var settings = new AppSettings
            {
                AppIdRealtime = photonConfig.AppId,
                AppVersion = photonConfig.AppVersion,
                FixedRegion = photonConfig.Region
            };
            if (string.Equals(photonConfig.AuthType, "custom", StringComparison.OrdinalIgnoreCase))
            {
                var auth = new AuthenticationValues(session.Uid)
                {
                    AuthType = CustomAuthenticationType.Custom
                };
                auth.AddAuthParameter("token", session.AccessToken);
                auth.AddAuthParameter("game_id", session.GameId);
                _client.AuthValues = auth;
            }
            _client.ConnectUsingSettings(settings);
            _serviceCts = new CancellationTokenSource();
            _ = Task.Run(async () =>
            {
                while (!_serviceCts.IsCancellationRequested)
                {
                    _client.Service();
                    await Task.Delay(15);
                }
            });
            return Task.CompletedTask;
        }

        public Task DisconnectAsync(CancellationToken ct)
        {
            _serviceCts?.Cancel();
            _client.Disconnect();
            return Task.CompletedTask;
        }

        public Task ListRoomsAsync(string mode, int limit, CancellationToken ct)
        {
            _client.OpJoinLobby(TypedLobby.Default);
            return Task.CompletedTask;
        }

        public Task CreateRoomAsync(RoomCreateOptions options, CancellationToken ct)
        {
            var enter = new EnterRoomParams
            {
                RoomName = options.Name,
                RoomOptions = new RoomOptions { MaxPlayers = (byte)Math.Min(options.MaxPlayers, 255), IsVisible = options.IsPublic, IsOpen = true }
            };
            _client.OpCreateRoom(enter);
            return Task.CompletedTask;
        }

        public Task JoinRoomAsync(string roomId, string password, CancellationToken ct)
        {
            _client.OpJoinRoom(new EnterRoomParams { RoomName = roomId });
            return Task.CompletedTask;
        }

        public Task LeaveRoomAsync(CancellationToken ct)
        {
            _client.OpLeaveRoom(false);
            return Task.CompletedTask;
        }

        public Task SetReadyAsync(bool ready, CancellationToken ct)
        {
            _client.LocalPlayer.SetCustomProperties(new Hashtable { { "ready", ready } });
            return Task.CompletedTask;
        }

        public Task StartMatchmakingAsync(string mode, int maxPlayers, CancellationToken ct)
        {
            _client.OpJoinRandomOrCreateRoom(new OpJoinRandomRoomParams(), new EnterRoomParams
            {
                RoomOptions = new RoomOptions { MaxPlayers = (byte)Math.Min(maxPlayers, 255) }
            });
            return Task.CompletedTask;
        }

        public Task CancelMatchmakingAsync(CancellationToken ct) => Task.CompletedTask;

        public Task TransferHostAsync(string targetUid, CancellationToken ct)
        {
            foreach (var p in _client.CurrentRoom.Players.Values)
            {
                if (p.UserId == targetUid)
                {
                    _client.CurrentRoom.SetMasterClient(p);
                    break;
                }
            }
            return Task.CompletedTask;
        }

        public Task SendRelayDataAsync(string bodyJson, string target, IEnumerable<string> targetUids, string channel, CancellationToken ct)
        {
            var opts = new RaiseEventArgs { Receivers = target == "host" ? ReceiverGroup.MasterClient : ReceiverGroup.Others };
            _client.OpRaiseEvent(RelayEventCode, bodyJson, opts, SendOptions.SendReliable);
            return Task.CompletedTask;
        }

        public void OnConnectedToMaster() => _dispatcher.Enqueue(() => Connected?.Invoke());
        public void OnConnected() { }
        public void OnDisconnected(DisconnectCause cause) => _dispatcher.Enqueue(() => Disconnected?.Invoke(cause.ToString()));
        public void OnRegionListReceived(RegionHandler regionHandler) { }
        public void OnCustomAuthenticationResponse(Dictionary<string, object> data) { }
        public void OnCustomAuthenticationFailed(string debugMessage) => _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(ErrorCodes.MpUnauthorized, debugMessage));
        public void OnFriendListUpdate(List<FriendInfo> friendList) { }
        public void OnCreatedRoom() { }
        public void OnCreateRoomFailed(short returnCode, string message) => _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(returnCode, message));
        public void OnJoinedRoom()
        {
            var snap = new RoomSnapshot
            {
                Summary = new RoomSummary { RoomId = _client.CurrentRoom.Name, Name = _client.CurrentRoom.Name, MaxPlayers = _client.CurrentRoom.MaxPlayers, PlayerCount = _client.CurrentRoom.PlayerCount, HostUid = _client.CurrentRoom.MasterClientId.ToString() }
            };
            CurrentRoom = snap;
            _dispatcher.Enqueue(() => RoomJoined?.Invoke(snap));
        }
        public void OnJoinRoomFailed(short returnCode, string message) => _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(returnCode, message));
        public void OnJoinRandomFailed(short returnCode, string message) => _dispatcher.Enqueue(() => ErrorOccurred?.Invoke(returnCode, message));
        public void OnLeftRoom() { CurrentRoom = null; _dispatcher.Enqueue(() => RoomLeft?.Invoke("")); }
        public void OnJoinedLobby() { }
        public void OnLeftLobby() { }
        public void OnRoomListUpdate(List<RoomInfo> roomList)
        {
            var outList = new List<RoomSummary>();
            foreach (var r in roomList)
                outList.Add(new RoomSummary { RoomId = r.Name, Name = r.Name, PlayerCount = r.PlayerCount, MaxPlayers = r.MaxPlayers, IsPublic = r.IsVisible });
            _dispatcher.Enqueue(() => RoomListReceived?.Invoke(outList));
        }
        public void OnLobbyStatisticsUpdate(List<TypedLobbyInfo> lobbyStatistics) { }
        public void OnEvent(EventData photonEvent)
        {
            if (photonEvent.Code == RelayEventCode)
            {
                var rm = new RelayMessage { FromUid = photonEvent.Sender.ToString(), BodyJson = photonEvent.CustomData?.ToString() ?? "{}" };
                _dispatcher.Enqueue(() => RelayDataReceived?.Invoke(rm));
            }
        }
        public void Dispose()
        {
            _serviceCts?.Cancel();
            _client.RemoveCallbackTarget(this);
            _client.Disconnect();
        }
    }
}
#endif
