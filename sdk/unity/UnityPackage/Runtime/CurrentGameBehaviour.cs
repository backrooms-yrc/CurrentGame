using CurrentGame.Sdk.Core;
using CurrentGame.Sdk.Multiplayer;
using UnityEngine;

namespace CurrentGame.Unity
{
    /// <summary>
    /// Drop-in MonoBehaviour hosting CurrentGameClient, MultiplayerManager, and main-thread callback dispatch.
    /// </summary>
    public class CurrentGameBehaviour : MonoBehaviour
    {
        public static CurrentGameBehaviour Instance { get; private set; }

        [Header("Platform Settings")]
        public string baseUrl = "https://game.20110208.xyz";
        public string gameId = "demo_game";
        public string appSecret = "";
        public string clientVersion = "1.0.0";
        public string channel = "default";
        public bool enableHmac = true;

        [Header("Offline / Fallback Testing")]
        public bool useOfflineConfig;
        public string offlineWsUrl = "ws://127.0.0.1:3080/v1/ws";
        public string offlinePhotonAppId = "";
        public string offlinePhotonRegion = "asia";

        public CurrentGameClient Client { get; private set; }
        public MultiplayerManager Multiplayer { get; private set; }

        protected virtual void Awake()
        {
            if (Instance != null && Instance != this)
            {
                Destroy(gameObject);
                return;
            }
            Instance = this;
            DontDestroyOnLoad(gameObject);
            InitializeClient();
        }

        public void InitializeClient()
        {
            Multiplayer?.Dispose();
            Client?.Dispose();

            var opts = new CurrentGameOptions
            {
                BaseUrl = baseUrl,
                GameId = gameId,
                AppSecret = appSecret,
                ClientVersion = clientVersion,
                Channel = channel,
                EnableHmac = enableHmac
            };
            if (useOfflineConfig)
            {
                opts.OfflineConfigOverride = new MultiplayerConfig
                {
                    GameId = gameId,
                    ProviderDefault = ProviderKind.CurrentGame,
                    SelfHosted = new SelfHostedConfig { WsUrl = offlineWsUrl, HeartbeatInterval = 10 },
                    Photon = new PhotonConfig { Enabled = !string.IsNullOrEmpty(offlinePhotonAppId), AppId = offlinePhotonAppId, Region = offlinePhotonRegion }
                };
            }
            Client = new CurrentGameClient(opts);
            Multiplayer = new MultiplayerManager(Client, CreatePhotonBridge);
        }

        protected virtual IPhotonBridge CreatePhotonBridge()
        {
#if CG_PHOTON_REALTIME
            return new PhotonRealtimeBridge(MainThreadDispatcher.Shared);
#else
            return new SimulatedPhotonBridge(MainThreadDispatcher.Shared);
#endif
        }

        protected virtual void Update()
        {
            MainThreadDispatcher.Shared.Tick();
        }

        protected virtual void OnDestroy()
        {
            if (Instance == this)
            {
                Multiplayer?.Dispose();
                Client?.Dispose();
                Instance = null;
            }
        }
    }
}
