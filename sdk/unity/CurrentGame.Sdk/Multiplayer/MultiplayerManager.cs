using System;
using System.Threading;
using System.Threading.Tasks;
using CurrentGame.Sdk.Core;

namespace CurrentGame.Sdk.Multiplayer
{
    /// <summary>
    /// Manages hot-swapping between self-hosted CurrentGameProvider and PhotonProvider at runtime.
    /// </summary>
    public sealed class MultiplayerManager : IDisposable
    {
        private readonly CurrentGameClient _client;
        private readonly Func<IPhotonBridge>? _photonBridgeFactory;
        private readonly MainThreadDispatcher _dispatcher;

        public IMultiplayerProvider? ActiveProvider { get; private set; }
        public ProviderKind? ActiveKind => ActiveProvider?.Kind;
        public event Action<ProviderKind, IMultiplayerProvider>? ProviderSwitched;

        public MultiplayerManager(
            CurrentGameClient client,
            Func<IPhotonBridge>? photonBridgeFactory = null,
            MainThreadDispatcher? dispatcher = null)
        {
            _client = client ?? throw new ArgumentNullException(nameof(client));
            _photonBridgeFactory = photonBridgeFactory;
            _dispatcher = dispatcher ?? MainThreadDispatcher.Shared;
        }

        public async Task<IMultiplayerProvider> SwitchProviderAsync(
            ProviderKind kind,
            MultiplayerConfig? configOverride = null,
            CancellationToken ct = default)
        {
            if (_client.Session == null)
                throw new CurrentGameException(ErrorCodes.Unauthorized, "Login required before connecting multiplayer");

            var cfg = configOverride ?? _client.LastConfig ?? await _client.GetMultiplayerConfigAsync(ct).ConfigureAwait(false);

            if (ActiveProvider != null)
            {
                await ActiveProvider.DisconnectAsync(ct).ConfigureAwait(false);
                ActiveProvider.Dispose();
                ActiveProvider = null;
            }

            IMultiplayerProvider next = kind == ProviderKind.Photon
                ? (IMultiplayerProvider)new PhotonProvider(_photonBridgeFactory?.Invoke() ?? new SimulatedPhotonBridge(_dispatcher))
                : new CurrentGameProvider(_dispatcher);

            await next.ConnectAsync(_client.Session, cfg, ct).ConfigureAwait(false);
            ActiveProvider = next;
            _dispatcher.Enqueue(() => ProviderSwitched?.Invoke(kind, next));
            return next;
        }

        public void Dispose()
        {
            ActiveProvider?.Dispose();
            ActiveProvider = null;
        }
    }
}
