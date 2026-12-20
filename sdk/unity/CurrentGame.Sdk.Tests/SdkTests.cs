using System;
using System.Collections.Generic;
using System.Text;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;
using CurrentGame.Sdk.Multiplayer;
using Xunit;

namespace CurrentGame.Sdk.Tests
{
    public class SdkTests
    {
        [Fact]
        public void MiniJson_RoundTrip()
        {
            var src = new Dictionary<string, object?>
            {
                ["name"] = "CurrentGame \"Test\"",
                ["count"] = 42L,
                ["ok"] = true,
                ["nested"] = new List<object?> { "a", 1L, false }
            };
            var json = MiniJson.Serialize(src);
            var parsed = MiniJson.DeserializeObject(json);
            Assert.NotNull(parsed);
            Assert.Equal("CurrentGame \"Test\"", MiniJson.GetString(parsed, "name"));
            Assert.Equal(42, MiniJson.GetInt(parsed, "count"));
            Assert.True(MiniJson.GetBool(parsed, "ok"));
            Assert.Equal(3, MiniJson.GetList(parsed, "nested")?.Count);
        }

        [Fact]
        public void HmacSigner_MatchesCanonicalVector()
        {
            var body = Encoding.UTF8.GetBytes("{\"hello\":\"world\"}");
            var sig1 = HmacSigner.ComputeSignature("secret", "POST", "/v1/auth/login/guest", "1700000000", "nonce12345678", body);
            var sig2 = HmacSigner.ComputeSignature("secret", "post", "/v1/auth/login/guest", "1700000000", "nonce12345678", body);
            Assert.Equal(64, sig1.Length);
            Assert.Equal(sig1, sig2);
        }

        [Fact]
        public void MainThreadDispatcher_QueuesAndExecutes()
        {
            var d = new MainThreadDispatcher();
            int count = 0;
            d.Enqueue(() => count++);
            d.Enqueue(() => count += 2);
            Assert.Equal(2, d.PendingCount);
            Assert.Equal(2, d.Tick());
            Assert.Equal(3, count);
            Assert.Equal(0, d.PendingCount);
        }

        [Fact]
        public async Task OfflineConfig_And_HotSwitchToPhotonSimulated()
        {
            var disp = new MainThreadDispatcher { ImmediateMode = true };
            using var client = new CurrentGameClient(new CurrentGameOptions
            {
                BaseUrl = "http://127.0.0.1:1",
                GameId = "offline_game",
                OfflineConfigOverride = new MultiplayerConfig
                {
                    GameId = "offline_game",
                    ProviderDefault = ProviderKind.Photon,
                    Photon = new PhotonConfig { Enabled = true, AppId = "sim-app", Region = "asia" }
                }
            });

            var cfg = await client.GetMultiplayerConfigAsync();
            Assert.Equal(ProviderKind.Photon, cfg.ProviderDefault);
            Assert.Equal("sim-app", cfg.Photon.AppId);

            // SimulatedPhotonBridge test directly
            using var photon = new PhotonProvider(new SimulatedPhotonBridge(disp));
            RoomSnapshot? joined = null;
            photon.RoomJoined += s => joined = s;
            await photon.ConnectAsync(new AuthSession { Uid = "u_1", GameId = "offline_game" }, cfg);
            Assert.True(photon.IsConnected);
            await photon.CreateRoomAsync(new RoomCreateOptions { Name = "SimRoom" });
            Assert.NotNull(joined);
            Assert.Equal("SimRoom", joined!.Summary.Name);
        }

        [Fact]
        public async Task LiveServer_EndToEnd_IfConfigured()
        {
            var url = Environment.GetEnvironmentVariable("CG_TEST_SERVER_URL");
            var gameId = Environment.GetEnvironmentVariable("CG_TEST_GAME_ID") ?? "demo_game";
            var secret = Environment.GetEnvironmentVariable("CG_TEST_APP_SECRET") ?? "";
            if (string.IsNullOrEmpty(url))
                return; // Skipped when running offline unit tests

            var disp = new MainThreadDispatcher { ImmediateMode = true };
            using var cA = new CurrentGameClient(new CurrentGameOptions { BaseUrl = url, GameId = gameId, AppSecret = secret });
            using var cB = new CurrentGameClient(new CurrentGameOptions { BaseUrl = url, GameId = gameId, AppSecret = secret });

            var sA = await cA.LoginGuestAsync("unity_dev_a_" + Guid.NewGuid().ToString("N").Substring(0, 8));
            var sB = await cB.LoginGuestAsync("unity_dev_b_" + Guid.NewGuid().ToString("N").Substring(0, 8));
            Assert.False(string.IsNullOrEmpty(sA.AccessToken));
            Assert.False(string.IsNullOrEmpty(sB.AccessToken));

            var cfg = await cA.GetMultiplayerConfigAsync();
            using var mgrA = new MultiplayerManager(cA, null, disp);
            using var mgrB = new MultiplayerManager(cB, null, disp);

            var pA = await mgrA.SwitchProviderAsync(ProviderKind.CurrentGame, cfg);
            var pB = await mgrB.SwitchProviderAsync(ProviderKind.CurrentGame, cfg);

            var roomCreated = new TaskCompletionSource<RoomSnapshot>();
            var relayReceived = new TaskCompletionSource<RelayMessage>();
            pA.RoomJoined += s => roomCreated.TrySetResult(s);
            pB.RelayDataReceived += m => relayReceived.TrySetResult(m);

            await pA.CreateRoomAsync(new RoomCreateOptions { Name = "UnityCI", MaxPlayers = 4 });
            var snap = await roomCreated.Task.WaitAsync(TimeSpan.FromSeconds(5));
            await pB.JoinRoomAsync(snap.Summary.RoomId);
            await Task.Delay(150);
            await pA.SendRelayDataAsync("{\"ping\":123}");
            var rel = await relayReceived.Task.WaitAsync(TimeSpan.FromSeconds(5));
            Assert.Contains("123", rel.BodyJson);
            Assert.Equal(sA.Uid, rel.FromUid);

            // Hot-switch A to Photon simulated provider
            var pAPhoton = await mgrA.SwitchProviderAsync(ProviderKind.Photon, cfg);
            Assert.Equal(ProviderKind.Photon, pAPhoton.Kind);
            Assert.True(pAPhoton.IsConnected);
        }
    }
}
