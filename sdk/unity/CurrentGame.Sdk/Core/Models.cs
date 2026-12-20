using System.Collections.Generic;

namespace CurrentGame.Sdk.Core
{
    public enum ProviderKind
    {
        CurrentGame = 0,
        Photon = 1
    }

    public sealed class CurrentGameOptions
    {
        public string BaseUrl { get; set; } = "http://127.0.0.1:3080";
        public string GameId { get; set; } = "demo_game";
        public string AppSecret { get; set; } = "";
        public string ClientVersion { get; set; } = "1.0.0";
        public string Channel { get; set; } = "default";
        public bool EnableHmac { get; set; } = true;
        public bool AutoRefreshToken { get; set; } = true;
        public MultiplayerConfig? OfflineConfigOverride { get; set; }
    }

    public sealed class UserProfile
    {
        public string Uid { get; set; } = "";
        public string Username { get; set; } = "";
        public string Nickname { get; set; } = "";
        public int Level { get; set; } = 1;
        public long Exp { get; set; }
        public string AvatarUrl { get; set; } = "";
    }

    public sealed class AuthSession
    {
        public string AccessToken { get; set; } = "";
        public string RefreshToken { get; set; } = "";
        public string Uid { get; set; } = "";
        public string GameId { get; set; } = "";
        public string Nonce { get; set; } = "";
        public long ExpiresAt { get; set; }
        public long RefreshExpiresAt { get; set; }
        public UserProfile? User { get; set; }
    }

    public sealed class EntitlementInfo
    {
        public string Uid { get; set; } = "";
        public string GameId { get; set; } = "";
        public bool Owned { get; set; }
        public string LicenseType { get; set; } = "";
    }

    public sealed class SelfHostedConfig
    {
        public string WsUrl { get; set; } = "ws://127.0.0.1:3080/v1/ws";
        public string KcpAddr { get; set; } = "";
        public int HeartbeatInterval { get; set; } = 10;
    }

    public sealed class PhotonConfig
    {
        public bool Enabled { get; set; }
        public string AppId { get; set; } = "";
        public string AppVersion { get; set; } = "1.0";
        public string Region { get; set; } = "asia";
        public string AuthType { get; set; } = "custom";
        public Dictionary<string, string> AuthValues { get; set; } = new Dictionary<string, string>();
    }

    public sealed class MultiplayerConfig
    {
        public string GameId { get; set; } = "";
        public string Uid { get; set; } = "";
        public ProviderKind ProviderDefault { get; set; } = ProviderKind.CurrentGame;
        public SelfHostedConfig SelfHosted { get; set; } = new SelfHostedConfig();
        public PhotonConfig Photon { get; set; } = new PhotonConfig();
    }

    public sealed class RoomCreateOptions
    {
        public string Name { get; set; } = "New Room";
        public string Mode { get; set; } = "default";
        public int MaxPlayers { get; set; } = 4;
        public bool IsPublic { get; set; } = true;
        public string Password { get; set; } = "";
        public Dictionary<string, string> Properties { get; set; } = new Dictionary<string, string>();
    }

    public sealed class PlayerInfo
    {
        public string Uid { get; set; } = "";
        public string Nickname { get; set; } = "";
        public int Level { get; set; } = 1;
        public bool Ready { get; set; }
        public bool IsHost { get; set; }
        public Dictionary<string, string> Properties { get; set; } = new Dictionary<string, string>();
    }

    public sealed class RoomSummary
    {
        public string RoomId { get; set; } = "";
        public string GameId { get; set; } = "";
        public string Name { get; set; } = "";
        public string Mode { get; set; } = "";
        public string HostUid { get; set; } = "";
        public int PlayerCount { get; set; }
        public int MaxPlayers { get; set; }
        public bool HasPassword { get; set; }
        public bool IsPublic { get; set; }
        public string State { get; set; } = "waiting";
        public Dictionary<string, string> Properties { get; set; } = new Dictionary<string, string>();
    }

    public sealed class RoomSnapshot
    {
        public RoomSummary Summary { get; set; } = new RoomSummary();
        public List<PlayerInfo> Players { get; set; } = new List<PlayerInfo>();
    }

    public sealed class RelayMessage
    {
        public string FromUid { get; set; } = "";
        public string Channel { get; set; } = "";
        public string BodyJson { get; set; } = "{}";
    }
}
