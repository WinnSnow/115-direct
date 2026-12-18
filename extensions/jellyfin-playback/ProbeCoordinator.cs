using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Text;

namespace DirectPlayback;

// The STRM reader and the encoder see the same signed URL. Keep only its
// full digest in memory and expose only a short correlation ID to the log.
internal readonly record struct ProbeKey(string SourceHash, bool AudioOnly)
{
    public string LogId => SourceHash[..12];
    public static string Hash(string text) => Convert.ToHexString(SHA256.HashData(Encoding.UTF8.GetBytes(text)));
}

internal sealed record ProbeFailure(string Reason, DateTime FailedUtc, long Timestamp,
    Guid? ItemId, string? Title, string? ErrorType, string? GatewayDns, double ElapsedMs, string? InitialReason);

internal sealed class ProbeCoordinator(Func<int> cooldownSeconds, TimeProvider clock)
{
    private const int MaxFailures = 4096;
    private readonly Dictionary<ProbeKey, ProbeFailure> _failures = new();
    private readonly Dictionary<Guid, ProbeKey> _failedSources = new();
    private readonly ConcurrentDictionary<ProbeKey, TaskCompletionSource> _running = new();

    // Library scans can reach the encoder without going through the item
    // lock. Wait only for completion, never share the other caller's result,
    // exception, or cancellation token.
    public async Task<TResult> RunAsync<TResult>(ProbeKey key, CancellationToken cancellation, Func<Task<TResult>> probe)
    {
        var done = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        while (true)
        {
            cancellation.ThrowIfCancellationRequested();
            var current = _running.GetOrAdd(key, done);
            if (current == done) break;
            await current.Task.WaitAsync(cancellation).ConfigureAwait(false);
        }
        try { return await probe().ConfigureAwait(false); }
        finally
        {
            _running.TryRemove(key, out _);
            done.SetResult();
        }
    }

    public void Failed(ProbeKey key, string reason, string? mediaId, string? errorType, string? dns, double elapsedMs, string? initialReason)
    {
        lock (_failures)
        {
            var previous = _failures.GetValueOrDefault(key);
            if (_failures.Count >= MaxFailures && previous is null)
                Forget(_failures.MinBy(pair => pair.Value.Timestamp).Key);
            var itemId = previous?.ItemId ?? (Guid.TryParse(mediaId, out var id) && id != Guid.Empty ? id : (Guid?)null);
            if (itemId.HasValue) Track(itemId.Value, key);
            _failures[key] = new(reason, clock.GetUtcNow().UtcDateTime, clock.GetTimestamp(),
                itemId, previous?.Title, errorType, dns, elapsedMs, initialReason);
        }
    }

    // The encoder can be called with no media ID. Associate the actual item
    // once the provider returns to the playback source manager.
    public ProbeFailure? ForItem(ProbeKey key, Guid itemId, string title)
    {
        lock (_failures)
        {
            // A changed STRM must not leave its previous URL in the failure
            // panel after the item has already recovered via a new source.
            if (_failedSources.TryGetValue(itemId, out var old) && old != key) Forget(old);
            if (!_failures.TryGetValue(key, out var failure)) return null;
            if (failure.Title is null)
            {
                if (failure.ItemId.HasValue) _failedSources.Remove(failure.ItemId.Value);
                Track(itemId, key);
                _failures[key] = failure = failure with { ItemId = itemId, Title = title };
            }
            return failure;
        }
    }

    // Both indexes are protected by the same lock.
    private void Track(Guid itemId, ProbeKey key)
    {
        if (_failedSources.TryGetValue(itemId, out var old) && old != key) Forget(old);
        _failedSources[itemId] = key;
    }

    private void Forget(ProbeKey key)
    {
        if (_failures.Remove(key, out var failure) && failure.ItemId.HasValue)
            _failedSources.Remove(failure.ItemId.Value);
    }

    public void ClearItem(Guid itemId, ProbeKey key)
    {
        lock (_failures)
        {
            if (_failedSources.TryGetValue(itemId, out var previous)) Forget(previous);
            Forget(key);
        }
    }

    public KeyValuePair<ProbeKey, ProbeFailure>[] Failures()
    {
        lock (_failures) return _failures.ToArray();
    }

    public void Clear(ProbeKey key, ProbeFailure? expected = null)
    {
        lock (_failures)
        {
            if (expected is null || ReferenceEquals(_failures.GetValueOrDefault(key), expected))
                Forget(key);
        }
    }

    // An expired entry no longer blocks a probe. Keep the failure until
    // success so Jellyfin's stale DateLastRefreshed cannot bootstrap a hit.
    public ProbeFailure? LastFailure(ProbeKey key)
    {
        lock (_failures) return _failures.GetValueOrDefault(key);
    }

    public int RetryAfter(ProbeFailure? failure) => failure is null ? 0 :
        Math.Max(0, (int)Math.Ceiling(cooldownSeconds() - clock.GetElapsedTime(failure.Timestamp).TotalSeconds));
}
