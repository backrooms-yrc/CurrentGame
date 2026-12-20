using System;
using System.Collections.Generic;
using System.Net.Http;
using System.Text;
using System.Threading;
using System.Threading.Tasks;

namespace CurrentGame.Sdk.Core
{
    public sealed class CurrentGameClient : IDisposable
    {
        private readonly CurrentGameOptions _options;
        private readonly HttpClient _http;
        private readonly SemaphoreSlim _refreshLock = new SemaphoreSlim(1, 1);
        private long _clockOffsetSec;

        public AuthSession? Session { get; private set; }
        public MultiplayerConfig? LastConfig { get; private set; }
        public CurrentGameOptions Options => _options;

        public CurrentGameClient(CurrentGameOptions options, HttpClient? httpClient = null)
        {
            _options = options ?? throw new ArgumentNullException(nameof(options));
            _options.BaseUrl = (_options.BaseUrl ?? "").TrimEnd('/');
            _http = httpClient ?? new HttpClient { Timeout = TimeSpan.FromSeconds(15) };
        }

        public async Task<long> SyncServerTimeAsync(CancellationToken ct = default)
        {
            var data = await SendAsync("GET", "/v1/meta/time", null, requireAuth: false, signHmac: false, ct).ConfigureAwait(false);
            long serverUnix = MiniJson.GetLong(data, "unix");
            if (serverUnix > 0)
            {
                _clockOffsetSec = serverUnix - DateTimeOffset.UtcNow.ToUnixTimeSeconds();
            }
            return serverUnix;
        }

        public async Task<AuthSession> RegisterAsync(string username, string password, string nickname = "", string deviceId = "", CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?>
            {
                ["game_id"] = _options.GameId,
                ["username"] = username,
                ["password"] = password,
                ["nickname"] = nickname,
                ["device_id"] = deviceId
            };
            var data = await SendAsync("POST", "/v1/auth/register", body, false, _options.EnableHmac, ct).ConfigureAwait(false);
            Session = ParseSession(data);
            return Session;
        }

        public async Task<AuthSession> LoginPasswordAsync(string username, string password, string deviceId = "", CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?>
            {
                ["game_id"] = _options.GameId,
                ["username"] = username,
                ["password"] = password,
                ["device_id"] = deviceId
            };
            var data = await SendAsync("POST", "/v1/auth/login/password", body, false, _options.EnableHmac, ct).ConfigureAwait(false);
            Session = ParseSession(data);
            return Session;
        }

        public async Task<AuthSession> LoginGuestAsync(string deviceId, string platform = "unity", string nickname = "", CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?>
            {
                ["game_id"] = _options.GameId,
                ["device_id"] = deviceId,
                ["platform"] = platform,
                ["nickname"] = nickname
            };
            var data = await SendAsync("POST", "/v1/auth/login/guest", body, false, _options.EnableHmac, ct).ConfigureAwait(false);
            Session = ParseSession(data);
            return Session;
        }

        public async Task<AuthSession> LoginOAuthAsync(string provider, string oauthToken, string deviceId = "", CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?>
            {
                ["game_id"] = _options.GameId,
                ["provider"] = provider,
                ["token"] = oauthToken,
                ["device_id"] = deviceId
            };
            var data = await SendAsync("POST", "/v1/auth/login/oauth", body, false, _options.EnableHmac, ct).ConfigureAwait(false);
            Session = ParseSession(data);
            return Session;
        }

        public async Task<AuthSession> RefreshTokenAsync(CancellationToken ct = default)
        {
            await _refreshLock.WaitAsync(ct).ConfigureAwait(false);
            try
            {
                if (Session == null || string.IsNullOrEmpty(Session.RefreshToken))
                    throw new CurrentGameException(ErrorCodes.Unauthorized, "No refresh token available");
                var body = new Dictionary<string, object?>
                {
                    ["refresh_token"] = Session.RefreshToken
                };
                var data = await SendAsync("POST", "/v1/auth/token/refresh", body, false, _options.EnableHmac, ct).ConfigureAwait(false);
                Session = ParseSession(data);
                return Session;
            }
            finally
            {
                _refreshLock.Release();
            }
        }

        public async Task LogoutAsync(CancellationToken ct = default)
        {
            if (Session == null) return;
            var body = new Dictionary<string, object?>
            {
                ["refresh_token"] = Session.RefreshToken,
                ["access_token"] = Session.AccessToken
            };
            try
            {
                await SendAsync("POST", "/v1/auth/token/revoke", body, false, false, ct).ConfigureAwait(false);
            }
            finally
            {
                Session = null;
            }
        }

        public async Task<UserProfile> GetProfileAsync(CancellationToken ct = default)
        {
            var data = await SendAsync("GET", "/v1/player/profile", null, true, false, ct).ConfigureAwait(false);
            return ParseUser(data);
        }

        public async Task<UserProfile> UpdateNicknameAsync(string nickname, CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?> { ["nickname"] = nickname };
            var data = await SendAsync("PATCH", "/v1/player/profile", body, true, _options.EnableHmac, ct).ConfigureAwait(false);
            return ParseUser(data);
        }

        public async Task<EntitlementInfo> GetEntitlementAsync(CancellationToken ct = default)
        {
            var path = "/v1/player/entitlement?game_id=" + Uri.EscapeDataString(_options.GameId);
            var data = await SendAsync("GET", path, null, true, false, ct).ConfigureAwait(false);
            return new EntitlementInfo
            {
                Uid = MiniJson.GetString(data, "uid"),
                GameId = MiniJson.GetString(data, "game_id"),
                Owned = MiniJson.GetBool(data, "owned"),
                LicenseType = MiniJson.GetString(data, "license_type")
            };
        }

        public async Task<MultiplayerConfig> GetMultiplayerConfigAsync(CancellationToken ct = default)
        {
            if (_options.OfflineConfigOverride != null)
            {
                LastConfig = _options.OfflineConfigOverride;
                return LastConfig;
            }
            var path = "/v1/multiplayer/config?game_id=" + Uri.EscapeDataString(_options.GameId) +
                       "&version=" + Uri.EscapeDataString(_options.ClientVersion) +
                       "&channel=" + Uri.EscapeDataString(_options.Channel);
            var data = await SendAsync("GET", path, null, true, false, ct).ConfigureAwait(false);
            var cfg = ParseMultiplayerConfig(data);
            LastConfig = cfg;
            return cfg;
        }

        public async Task<Dictionary<string, object?>?> ValidateRpcAsync(string action, Dictionary<string, object?> payload, CancellationToken ct = default)
        {
            var body = new Dictionary<string, object?>
            {
                ["action"] = action,
                ["payload"] = payload
            };
            return await SendAsync("POST", "/v1/rpc/validate", body, true, _options.EnableHmac, ct).ConfigureAwait(false);
        }

        private async Task<Dictionary<string, object?>?> SendAsync(
            string method,
            string pathWithQuery,
            object? bodyObj,
            bool requireAuth,
            bool signHmac,
            CancellationToken ct)
        {
            if (requireAuth)
            {
                if (Session == null || string.IsNullOrEmpty(Session.AccessToken))
                    throw new CurrentGameException(ErrorCodes.Unauthorized, "Not logged in");

                long now = DateTimeOffset.UtcNow.ToUnixTimeSeconds() + _clockOffsetSec;
                if (_options.AutoRefreshToken && Session.ExpiresAt > 0 && Session.ExpiresAt - now < 120)
                {
                    await RefreshTokenAsync(ct).ConfigureAwait(false);
                }
            }

            string bodyJson = bodyObj != null ? MiniJson.Serialize(bodyObj) : "";
            byte[] bodyBytes = Encoding.UTF8.GetBytes(bodyJson);

            using var req = new HttpRequestMessage(new HttpMethod(method), _options.BaseUrl + pathWithQuery);
            if (bodyObj != null)
            {
                req.Content = new ByteArrayContent(bodyBytes);
                req.Content.Headers.TryAddWithoutValidation("Content-Type", "application/json");
            }
            if (requireAuth && Session != null)
            {
                req.Headers.TryAddWithoutValidation("Authorization", "Bearer " + Session.AccessToken);
            }
            if (signHmac && !string.IsNullOrEmpty(_options.AppSecret))
            {
                string ts = (DateTimeOffset.UtcNow.ToUnixTimeSeconds() + _clockOffsetSec).ToString();
                string nonce = HmacSigner.GenerateNonce();
                string sig = HmacSigner.ComputeSignature(_options.AppSecret, method, pathWithQuery, ts, nonce, bodyBytes);
                req.Headers.TryAddWithoutValidation("X-CG-Game-Id", _options.GameId);
                req.Headers.TryAddWithoutValidation("X-CG-Timestamp", ts);
                req.Headers.TryAddWithoutValidation("X-CG-Nonce", nonce);
                req.Headers.TryAddWithoutValidation("X-CG-Signature", sig);
            }

            using var resp = await _http.SendAsync(req, ct).ConfigureAwait(false);
            string respText = await resp.Content.ReadAsStringAsync().ConfigureAwait(false);
            var root = MiniJson.DeserializeObject(respText);
            int code = MiniJson.GetInt(root, "code", resp.IsSuccessStatusCode ? 0 : ErrorCodes.InternalError);
            string msg = MiniJson.GetString(root, "msg", resp.ReasonPhrase ?? "error");
            if (code != ErrorCodes.Ok || !resp.IsSuccessStatusCode)
            {
                throw new CurrentGameException(code == 0 ? (int)resp.StatusCode : code, msg);
            }
            return MiniJson.GetDict(root, "data");
        }

        private static AuthSession ParseSession(Dictionary<string, object?>? d)
        {
            return new AuthSession
            {
                AccessToken = MiniJson.GetString(d, "access_token"),
                RefreshToken = MiniJson.GetString(d, "refresh_token"),
                Uid = MiniJson.GetString(d, "uid"),
                GameId = MiniJson.GetString(d, "game_id"),
                Nonce = MiniJson.GetString(d, "nonce"),
                ExpiresAt = MiniJson.GetLong(d, "expires_at"),
                RefreshExpiresAt = MiniJson.GetLong(d, "refresh_expires_at"),
                User = ParseUser(MiniJson.GetDict(d, "user"))
            };
        }

        private static UserProfile ParseUser(Dictionary<string, object?>? d)
        {
            return new UserProfile
            {
                Uid = MiniJson.GetString(d, "uid"),
                Username = MiniJson.GetString(d, "username"),
                Nickname = MiniJson.GetString(d, "nickname"),
                Level = MiniJson.GetInt(d, "level", 1),
                Exp = MiniJson.GetLong(d, "exp"),
                AvatarUrl = MiniJson.GetString(d, "avatar_url")
            };
        }

        private static MultiplayerConfig ParseMultiplayerConfig(Dictionary<string, object?>? d)
        {
            var sh = MiniJson.GetDict(d, "selfhosted");
            var ph = MiniJson.GetDict(d, "photon");
            var defStr = MiniJson.GetString(d, "provider_default", "currentgame");
            return new MultiplayerConfig
            {
                GameId = MiniJson.GetString(d, "game_id"),
                Uid = MiniJson.GetString(d, "uid"),
                ProviderDefault = string.Equals(defStr, "photon", StringComparison.OrdinalIgnoreCase)
                    ? ProviderKind.Photon
                    : ProviderKind.CurrentGame,
                SelfHosted = new SelfHostedConfig
                {
                    WsUrl = MiniJson.GetString(sh, "ws_url"),
                    KcpAddr = MiniJson.GetString(sh, "kcp_addr"),
                    HeartbeatInterval = MiniJson.GetInt(sh, "heartbeat_interval", 10)
                },
                Photon = new PhotonConfig
                {
                    Enabled = MiniJson.GetBool(ph, "enabled"),
                    AppId = MiniJson.GetString(ph, "app_id"),
                    AppVersion = MiniJson.GetString(ph, "app_version", "1.0"),
                    Region = MiniJson.GetString(ph, "region", "asia"),
                    AuthType = MiniJson.GetString(ph, "auth_type", "custom"),
                    AuthValues = MiniJson.GetStringMap(ph, "auth_values")
                }
            };
        }

        public void Dispose()
        {
            _http.Dispose();
            _refreshLock.Dispose();
        }
    }
}
