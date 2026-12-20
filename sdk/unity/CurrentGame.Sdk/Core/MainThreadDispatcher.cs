using System;
using System.Collections.Concurrent;

namespace CurrentGame.Sdk.Core
{
    /// <summary>
    /// Thread-safe callback dispatcher. Call Tick() from Unity MonoBehaviour.Update().
    /// </summary>
    public sealed class MainThreadDispatcher
    {
        private readonly ConcurrentQueue<Action> _queue = new ConcurrentQueue<Action>();
        public static MainThreadDispatcher Shared { get; } = new MainThreadDispatcher();

        public bool ImmediateMode { get; set; }

        public void Enqueue(Action action)
        {
            if (action == null) return;
            if (ImmediateMode)
            {
                action();
                return;
            }
            _queue.Enqueue(action);
        }

        public int Tick(int maxActions = 128)
        {
            int executed = 0;
            while (executed < maxActions && _queue.TryDequeue(out var action))
            {
                action();
                executed++;
            }
            return executed;
        }

        public int PendingCount => _queue.Count;
    }
}
