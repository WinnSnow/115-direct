using System.Diagnostics;
using System.Collections;
using System.ComponentModel;
using System.Net;
using System.Net.Sockets;
using System.Reflection;
using System.Runtime.ExceptionServices;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.MediaEncoding;
using MediaBrowser.Model.Dlna;
using MediaBrowser.Model.Dto;
using MediaBrowser.Model.MediaInfo;

namespace DirectPlayback;

public class ServiceProxy<T> : DispatchProxy, IDisposable where T : class
{
    private T _inner = null!;
    private PlaybackPolicy _policy = null!;

    public static T Wrap(T inner, PlaybackPolicy policy)
    {
        var result = Create<T, ServiceProxy<T>>();
        var proxy = (ServiceProxy<T>)(object)result;
        proxy._inner = inner;
        proxy._policy = policy;
        return result;
    }

    protected override object? Invoke(MethodInfo? method, object?[]? arguments)
    {
        ArgumentNullException.ThrowIfNull(method);
        arguments ??= [];
        if (typeof(T) == typeof(IMediaSourceManager) && method.Name == "GetPlaybackMediaSources"
            && arguments is [BaseItem item, _, true, _, CancellationToken])
        {
            var snapshot = _policy.Snapshot(item.Path);
            if (snapshot is not null) return PlaybackSources(method, arguments, item);
        }
        if (typeof(T) == typeof(IMediaEncoder) && method.Name == "GetMediaInfo"
            && arguments is [MediaInfoRequest request, CancellationToken cancellation]
            && _policy.IsProjectUrl(request.MediaSource.Path))
        {
            var original = FindMethod(_inner.GetType(), "GetMediaInfoInternal", 8);
            var extra = FindMethod(_inner.GetType(), "GetExtraArguments", 1);
            if (original is not null && extra is not null
                && FindField(_inner.GetType(), "_runningProcessesLock") is not null
                && FindField(_inner.GetType(), "_runningProcesses") is not null)
            {
                var key = new ProbeKey(ProbeKey.Hash(request.MediaSource.Path), request.MediaType == DlnaProfileType.Audio);
                return _policy.Probes.RunAsync(key, cancellation, () => Probe(request, cancellation, original, extra, key));
            }
            _policy.LogUnsupportedEncoder();
        }
        return Call(method, _inner, arguments);
    }

    private async Task<IReadOnlyList<MediaSourceInfo>> PlaybackSources(MethodInfo method, object?[] arguments, BaseItem item)
    {
        var watch = Stopwatch.StartNew();
        var cancellation = (CancellationToken)arguments[4]!;
        var gate = _policy.ItemLocks.GetOrAdd(item.Id, _ => new SemaphoreSlim(1, 1));
        await gate.WaitAsync(cancellation).ConfigureAwait(false);
        try
        {
            Task<IReadOnlyList<MediaSourceInfo>> GetSources(bool allowProbe)
            {
                var forwarded = (object?[])arguments.Clone();
                forwarded[2] = allowProbe;
                return (Task<IReadOnlyList<MediaSourceInfo>>)Call(method, _inner, forwarded)!;
            }

            var snapshot = _policy.Snapshot(item.Path);
            if (snapshot is null) return await GetSources(true).ConfigureAwait(false);

            var audioOnly = item.MediaType.ToString() == "Audio";
            var key = new ProbeKey(snapshot.SourceHash, audioOnly);
            var title = PlaybackPolicy.ItemTitle(item);
            var failure = _policy.Probes.ForItem(key, item.Id, title);
            if (failure is not null && _policy.RefreshRequestedAfter(item.Id, snapshot, failure.FailedUtc))
                _policy.Probes.Clear(key, failure);
            else
            {
                var retryAfter = _policy.Probes.RetryAfter(failure);
                if (retryAfter > 0)
                {
                    // Build a separate response even for items with no prior
                    // metadata. Do not fall through to the incomplete-data retry.
                    _policy.LogCooldown(key, item.Id, failure!.Reason, retryAfter);
                    return await GetSources(false).ConfigureAwait(false);
                }
            }

            var reusable = failure is null && _policy.CanReuse(item.Id, snapshot, item.DateLastRefreshed,
                PlaybackPolicy.Usable(item.GetMediaStreams(), item.RunTimeTicks, audioOnly));
            IReadOnlyList<MediaSourceInfo> result;
            // Recheck the returned sources, since a provider can return sources
            // other than the item's persisted primary source.
            bool UsableSources() => result.Count > 0 && result.All(source => PlaybackPolicy.Usable(source.MediaStreams, source.RunTimeTicks, audioOnly));
            try
            {
                result = await GetSources(!reusable).ConfigureAwait(false);
                if (reusable && !UsableSources())
                {
                    reusable = false;
                    result = await GetSources(true).ConfigureAwait(false);
                }
            }
            catch (Exception error) when (error is not OutOfMemoryException && !cancellation.IsCancellationRequested)
            {
                if (!reusable)
                {
                    if (_policy.Probes.LastFailure(key) is null)
                        _policy.Probes.Failed(key, "provider_error", item.Id.ToString("N"), error.GetType().Name,
                            null, watch.Elapsed.TotalMilliseconds, null);
                    _policy.Probes.ForItem(key, item.Id, title);
                    _policy.LogMetadata(item.Id, "probe_failed", watch.Elapsed.TotalMilliseconds);
                }
                throw;
            }
            cancellation.ThrowIfCancellationRequested();
            var after = _policy.Snapshot(item.Path);
            // The provider can swallow an encoder failure and return old
            // streams. Do not mark those fresh or consume a refresh marker.
            string mode;
            if (after?.Fingerprint != snapshot.Fingerprint) mode = "source_changed";
            else if (_policy.Probes.ForItem(key, item.Id, title) is not null) mode = "probe_failed";
            else if (!UsableSources())
            {
                // Some providers never reach the encoder. Surface their
                // incomplete result without inventing ffprobe attempts.
                var reason = result.Select(source => PlaybackPolicy.MissingInfo(source.MediaStreams, source.RunTimeTicks, audioOnly))
                    .FirstOrDefault(value => value is not null) ?? "missing_source";
                _policy.Probes.Failed(key, reason, item.Id.ToString("N"), null, null, watch.Elapsed.TotalMilliseconds, null);
                _policy.Probes.ForItem(key, item.Id, title);
                mode = "incomplete";
            }
            else
            {
                mode = reusable ? "reused" : "refreshed";
                _policy.Remember(item.Id, snapshot, reusable ? item.DateLastRefreshed : null, title);
            }
            _policy.LogMetadata(item.Id, mode, watch.Elapsed.TotalMilliseconds);
            return result;
        }
        finally
        {
            gate.Release();
        }
    }

    private async Task<MediaInfo> Probe(MediaInfoRequest request, CancellationToken cancellation, MethodInfo original, MethodInfo extra, ProbeKey key)
    {
        var failure = _policy.Probes.LastFailure(key);
        var retryAfter = _policy.Probes.RetryAfter(failure);
        if (retryAfter > 0)
        {
            _policy.LogCooldown(key, null, failure!.Reason, retryAfter);
            throw new InvalidOperationException($"115 Direct probe cooldown for {key.LogId}, retry in {retryAfter}s");
        }
        var encoder = (IMediaEncoder)(object)_inner;
        var originalArguments = (string)Call(extra, _inner, [request])!;
        // A settings update must not change the budget halfway through a round.
        var options = _policy.Options;
        string? initialReason = null;
        for (var tier = 0; tier < 2; tier++)
        {
            cancellation.ThrowIfCancellationRequested();
            var extended = tier == 1;
            using var timeout = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
            timeout.CancelAfter(TimeSpan.FromSeconds(extended ? options.ExtendedTimeoutSeconds : options.InitialTimeoutSeconds));
            var probeArguments = PlaybackPolicy.ProbeArguments(originalArguments,
                extended ? options.ExtendedProbeBytes : options.InitialProbeBytes,
                extended ? options.ExtendedAnalyzeSeconds : options.InitialAnalyzeSeconds);
            var watch = Stopwatch.StartNew();
            try
            {
                var (task, process) = StartTrackedProbe(original,
                    [encoder.GetInputArgument(request.MediaSource.Path, request.MediaSource), request.MediaSource.Path,
                     request.MediaSource.Protocol, request.ExtractChapters, probeArguments,
                     key.AudioOnly, request.MediaSource.VideoType, timeout.Token]);
                using var cleanup = timeout.Token.Register(() =>
                {
                    // Process.Dispose alone does not stop ffprobe on this
                    // Jellyfin version. Kill only the process started by this
                    // invocation, including on a caller cancellation.
                    try { if (process is not null && !process.HasExited) process.Kill(entireProcessTree: true); }
                    catch (Exception error) when (error is InvalidOperationException or Win32Exception) { }
                });
                var result = await task.ConfigureAwait(false);
                timeout.Token.ThrowIfCancellationRequested();
                var reason = PlaybackPolicy.MissingInfo(result.MediaStreams, result.RunTimeTicks, key.AudioOnly);
                _policy.LogProbe(key, options, extended, watch.Elapsed.TotalMilliseconds, reason);
                if (reason is null)
                {
                    _policy.Probes.Clear(key);
                    return result;
                }
                if (extended) _policy.Probes.Failed(key, reason, request.MediaSource.Id, null, null, watch.Elapsed.TotalMilliseconds, initialReason);
                else initialReason = reason;
            }
            catch (Exception error) when (error is not OutOfMemoryException)
            {
                watch.Stop();
                // Killing ffprobe can surface as an I/O or JSON error even
                // when the caller, or our own tier deadline, cancelled it.
                if (cancellation.IsCancellationRequested)
                {
                    _policy.LogProbe(key, options, extended, watch.Elapsed.TotalMilliseconds, "caller_cancelled", error);
                    cancellation.ThrowIfCancellationRequested();
                }
                var reason = timeout.IsCancellationRequested ? "timeout" : FailureReason(error);
                var dns = extended && reason == "no_streams_or_format"
                    ? await GatewayDns(request.MediaSource.Path, cancellation).ConfigureAwait(false) : null;
                cancellation.ThrowIfCancellationRequested();
                _policy.LogProbe(key, options, extended, watch.Elapsed.TotalMilliseconds, reason, error, dns);
                if (extended)
                {
                    _policy.Probes.Failed(key, reason, request.MediaSource.Id, error.GetType().Name, dns, watch.Elapsed.TotalMilliseconds, initialReason);
                    throw;
                }
                initialReason = reason;
            }
        }
        throw new InvalidOperationException("115 media probe did not produce usable media information within the bounded probe tiers");
    }

    private static string FailureReason(Exception error)
    {
        var cause = error.GetBaseException();
        return cause switch
        {
            TimeoutException => "timeout",
            OperationCanceledException => "encoder_cancelled",
            HttpRequestException { StatusCode: { } status } => $"http_{(int)status}",
            SocketException socket => $"socket_{socket.SocketErrorCode}",
            _ when cause.Message.Contains("streams and format are both null", StringComparison.OrdinalIgnoreCase) => "no_streams_or_format",
            _ when cause.Message.Contains("Failed to resolve hostname", StringComparison.OrdinalIgnoreCase) => "dns_failure",
            _ when cause.Message.Contains("Invalid data found when processing input", StringComparison.OrdinalIgnoreCase) => "invalid_input",
            System.Text.Json.JsonException => "invalid_probe_json",
            IOException => "io_error",
            Win32Exception => "process_error",
            _ => "encoder_error"
        };
    }

    // Jellyfin 12.1 inherits ffprobe stderr and exposes only a generic empty
    // result exception. Check just the configured gateway's host, once per
    // failed round, without making another HTTP request or logging the URL.
    private static async Task<string> GatewayDns(string path, CancellationToken cancellation)
    {
        var host = new Uri(path).DnsSafeHost;
        if (IPAddress.TryParse(host, out _)) return "ip_literal";
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellation);
        deadline.CancelAfter(TimeSpan.FromMilliseconds(500));
        try
        {
            var addresses = await Dns.GetHostAddressesAsync(host, deadline.Token).WaitAsync(deadline.Token).ConfigureAwait(false);
            return addresses.Length == 0 ? "no_addresses" : "resolved";
        }
        catch (OperationCanceledException) when (!cancellation.IsCancellationRequested) { return "timeout"; }
        catch (SocketException error) { return error.SocketErrorCode.ToString(); }
        catch (ArgumentException) { return "invalid_host"; }
        catch (Exception error) when (error is not (OutOfMemoryException or OperationCanceledException)) { return "lookup_error"; }
    }

    private (Task<MediaInfo> Task, Process? Process) StartTrackedProbe(MethodInfo method, object?[] arguments)
    {
        var type = _inner.GetType();
        var guard = FindField(type, "_runningProcessesLock")?.GetValue(_inner)
            ?? throw new NotSupportedException("Jellyfin probe process lock is unavailable");
        var processes = FindField(type, "_runningProcesses")?.GetValue(_inner) as IEnumerable
            ?? throw new NotSupportedException("Jellyfin probe process registry is unavailable");
        // GetMediaInfoInternal starts the process synchronously before its first
        // await. Holding its existing registry lock isolates that exact start
        // from probes launched by other callers. .NET Lock and Monitor differ.
        if (guard is System.Threading.Lock nativeLock)
        {
            lock (nativeLock) return Start();
        }
        lock (guard) return Start();

        (Task<MediaInfo>, Process?) Start()
        {
            var before = processes.Cast<object>().ToHashSet(ReferenceEqualityComparer.Instance);
            var task = (Task<MediaInfo>)Call(method, _inner, arguments)!;
            var wrapper = processes.Cast<object>().FirstOrDefault(value => !before.Contains(value));
            var process = wrapper?.GetType().GetProperty("Process")?.GetValue(wrapper) as Process;
            return (task, process);
        }
    }

    private static FieldInfo? FindField(Type type, string name)
    {
        for (Type? current = type; current is not null; current = current.BaseType)
        {
            var field = current.GetField(name, BindingFlags.Instance | BindingFlags.NonPublic | BindingFlags.DeclaredOnly);
            if (field is not null) return field;
        }
        return null;
    }

    private static MethodInfo? FindMethod(Type type, string name, int parameters)
    {
        for (Type? current = type; current is not null; current = current.BaseType)
        {
            var method = current.GetMethods(BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.DeclaredOnly)
                .FirstOrDefault(m => m.Name == name && m.GetParameters().Length == parameters);
            if (method is not null) return method;
        }
        return null;
    }

    private static object? Call(MethodInfo method, object target, object?[] arguments)
    {
        try { return method.Invoke(target, arguments); }
        catch (TargetInvocationException error) when (error.InnerException is not null)
        {
            ExceptionDispatchInfo.Capture(error.InnerException).Throw();
            throw;
        }
    }

    public void Dispose()
    {
        if (_inner is IDisposable disposable) disposable.Dispose();
    }
}
