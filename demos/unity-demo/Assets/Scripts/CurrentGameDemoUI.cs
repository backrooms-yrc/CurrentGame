using System;
using System.Collections.Generic;
using CurrentGame.Sdk.Core;
using CurrentGame.Sdk.Multiplayer;
using CurrentGame.Unity;
using UnityEngine;

/// <summary>
/// Minimal zero-asset IMGUI demo: Login -> Choose Provider -> Create/Join Room -> Ready -> Relay.
/// Attach to an empty GameObject alongside CurrentGameBehaviour.
/// </summary>
public class CurrentGameDemoUI : MonoBehaviour
{
    public CurrentGameBehaviour sdk;

    private string _username = "demo_player";
    private string _password = "Password123!";
    private string _roomName = "Unity Room";
    private string _roomIdInput = "";
    private string _relayMsg = "hello from unity";
    private ProviderKind _selectedProvider = ProviderKind.CurrentGame;
    private readonly List<string> _logs = new List<string>();
    private List<RoomSummary> _rooms = new List<RoomSummary>();
    private Vector2 _scroll;
    private bool _ready;

    private void Awake()
    {
        if (sdk == null) sdk = FindObjectOfType<CurrentGameBehaviour>();
    }

    private void Log(string msg)
    {
        _logs.Add($"[{DateTime.Now:HH:mm:ss}] {msg}");
        if (_logs.Count > 50) _logs.RemoveAt(0);
    }

    private void BindEvents(IMultiplayerProvider p)
    {
        p.Connected += () => Log($"Connected ({p.Kind})");
        p.Disconnected += r => Log($"Disconnected: {r}");
        p.ErrorOccurred += (c, m) => Log($"Error {c}: {m}");
        p.RoomListReceived += list => { _rooms = list; Log($"Rooms: {list.Count}"); };
        p.RoomJoined += s => { _roomIdInput = s.Summary.RoomId; Log($"Joined room {s.Summary.RoomId} (host={s.Summary.HostUid})"); };
        p.PlayerJoined += pl => Log($"Player joined: {pl.Nickname} ({pl.Uid})");
        p.PlayerLeft += uid => Log($"Player left: {uid}");
        p.PlayerReadyChanged += (uid, r) => Log($"Ready {uid} => {r}");
        p.HostMigrated += uid => Log($"Host migrated => {uid}");
        p.RelayDataReceived += rm => Log($"Relay from {rm.FromUid}: {rm.BodyJson}");
        p.ForceKicked += (c, m) => Log($"FORCE KICKED {c}: {m}");
    }

    private void OnGUI()
    {
        if (sdk == null || sdk.Client == null)
        {
            GUILayout.Label("Attach CurrentGameBehaviour to scene.");
            return;
        }
        GUILayout.BeginArea(new Rect(16, 16, 520, Screen.height - 32));
        GUILayout.Label("<b>CurrentGame Unity Demo</b>", new GUIStyle(GUI.skin.label) { richText = true, fontSize = 18 });
        GUILayout.Label($"Server: {sdk.baseUrl} | GameId: {sdk.gameId}");
        GUILayout.Label($"UID: {sdk.Client.Session?.Uid ?? "(not logged in)"}");

        GUILayout.BeginHorizontal();
        _username = GUILayout.TextField(_username, GUILayout.Width(160));
        _password = GUILayout.PasswordField(_password, '*', GUILayout.Width(140));
        if (GUILayout.Button("Register")) Run(async () => { var s = await sdk.Client.RegisterAsync(_username, _password); Log("Registered " + s.Uid); });
        if (GUILayout.Button("Login")) Run(async () => { var s = await sdk.Client.LoginPasswordAsync(_username, _password); Log("Logged in " + s.Uid); });
        if (GUILayout.Button("Guest")) Run(async () => { var s = await sdk.Client.LoginGuestAsync(SystemInfo.deviceUniqueIdentifier); Log("Guest " + s.Uid); });
        GUILayout.EndHorizontal();

        GUILayout.Space(8);
        GUILayout.BeginHorizontal();
        if (GUILayout.Button("Fetch Config")) Run(async () => { var c = await sdk.Client.GetMultiplayerConfigAsync(); _selectedProvider = c.ProviderDefault; Log($"Config default={c.ProviderDefault}, photon={c.Photon.Enabled}"); });
        if (GUILayout.Button("Use CurrentGame")) { _selectedProvider = ProviderKind.CurrentGame; Switch(); }
        if (GUILayout.Button("Use Photon")) { _selectedProvider = ProviderKind.Photon; Switch(); }
        GUILayout.EndHorizontal();

        GUILayout.Space(8);
        GUILayout.BeginHorizontal();
        _roomName = GUILayout.TextField(_roomName, GUILayout.Width(160));
        if (GUILayout.Button("Create Room")) Run(() => sdk.Multiplayer.ActiveProvider.CreateRoomAsync(new RoomCreateOptions { Name = _roomName, MaxPlayers = 4 }));
        if (GUILayout.Button("List Rooms")) Run(() => sdk.Multiplayer.ActiveProvider.ListRoomsAsync());
        if (GUILayout.Button("Matchmake")) Run(() => sdk.Multiplayer.ActiveProvider.StartMatchmakingAsync("default", 2));
        GUILayout.EndHorizontal();

        GUILayout.BeginHorizontal();
        _roomIdInput = GUILayout.TextField(_roomIdInput, GUILayout.Width(180));
        if (GUILayout.Button("Join Room")) Run(() => sdk.Multiplayer.ActiveProvider.JoinRoomAsync(_roomIdInput));
        if (GUILayout.Button("Leave")) Run(() => sdk.Multiplayer.ActiveProvider.LeaveRoomAsync());
        if (GUILayout.Button(_ready ? "Unready" : "Ready")) { _ready = !_ready; Run(() => sdk.Multiplayer.ActiveProvider.SetReadyAsync(_ready)); }
        GUILayout.EndHorizontal();

        GUILayout.BeginHorizontal();
        _relayMsg = GUILayout.TextField(_relayMsg, GUILayout.Width(280));
        if (GUILayout.Button("Send Relay")) Run(() => sdk.Multiplayer.ActiveProvider.SendRelayDataAsync($"{{\"msg\":\"{_relayMsg}\"}}"));
        GUILayout.EndHorizontal();

        if (_rooms.Count > 0)
        {
            GUILayout.Label("Public Rooms:");
            foreach (var r in _rooms)
            {
                if (GUILayout.Button($"{r.Name} [{r.PlayerCount}/{r.MaxPlayers}] ({r.RoomId})"))
                {
                    _roomIdInput = r.RoomId;
                    Run(() => sdk.Multiplayer.ActiveProvider.JoinRoomAsync(r.RoomId));
                }
            }
        }

        GUILayout.Space(8);
        _scroll = GUILayout.BeginScrollView(_scroll, GUILayout.Height(240));
        foreach (var line in _logs) GUILayout.Label(line);
        GUILayout.EndScrollView();
        GUILayout.EndArea();
    }

    private void Switch()
    {
        Run(async () =>
        {
            var p = await sdk.Multiplayer.SwitchProviderAsync(_selectedProvider);
            BindEvents(p);
            Log("Switched provider to " + p.Kind);
        });
    }

    private async void Run(Func<System.Threading.Tasks.Task> action)
    {
        try
        {
            await action();
        }
        catch (Exception ex)
        {
            Log("ERR: " + ex.Message);
        }
    }
}
