using System.Collections.Concurrent;
using System.Reflection;
using System.Text.Json;
using DirectPlayback;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.MediaEncoding;
using MediaBrowser.Model.Dlna;
using MediaBrowser.Model.Dto;
using MediaBrowser.Model.MediaInfo;
using Microsoft.Extensions.Logging;
using static PolicyTests;

public static class ProbeFailureTests
{
    private sealed class Clock : TimeProvider
    {
        private DateTimeOffset _now = DateTimeOffset.UtcNow.AddMinutes(1);
        public override DateTimeOffset GetUtcNow() => _now;
        public override long GetTimestamp() => _now.Ticks;
        public override long TimestampFrequency => TimeSpan.TicksPerSecond;
        public void Advance(int seconds) => _now = _now.AddSeconds(seconds);
    }

    private sealed class Logs : ILogger<PlaybackPolicy>
    {
        public readonly ConcurrentQueue<string> Lines = new();
        public bool IsEnabled(LogLevel level) => true;
        public IDisposable? BeginScope<TState>(TState state) where TState : notnull => null;
        public void Log<TState>(LogLevel level, EventId id, TState state, Exception? error, Func<TState, Exception?, string> format)
            => Lines.Enqueue($"{level} {format(state, error)} {error}");
        public bool Has(string text) => Lines.Any(line => line.Contains(text));
    }

    private static async Task Expect<T>(Func<Task> action) where T : Exception
    {
        try { await action(); }
        catch (T) { return; }
        throw new Exception($"Expected {typeof(T).Name}");
    }

    public static async Task Run(string root)
    {
        var optionsPath = Path.Combine(root, "cooldown-options.json");
        var statePath = Path.Combine(root, "cooldown-state.json");
        var clock = new Clock();
        var logs = new Logs();
        var options = new PolicyOptions
        {
            StrmRoots = [root], GatewayOrigins = ["http://localhost:9096"],
            InitialTimeoutSeconds = 1, ExtendedTimeoutSeconds = 1
        };
        File.WriteAllText(optionsPath, JsonSerializer.Serialize(options));
        using var policy = new PlaybackPolicy(optionsPath, statePath, logs, clock);
        var inner = DispatchProxy.Create<IMediaEncoder, FakeEncoder>();
        var fake = (FakeEncoder)(object)inner;
        var encoder = ServiceProxy<IMediaEncoder>.Wrap(inner, policy);
        const string url = "http://localhost:9096/direct/episode?sig=PRIVATE&jellyfin_sig=OTHER";
        var request = new MediaInfoRequest { MediaSource = new() { Path = url, Protocol = MediaProtocol.Http }, MediaType = DlnaProfileType.Video };
        Task<MediaInfo> Probe() => encoder.GetMediaInfo(request, CancellationToken.None);

        fake.Probe = (_, _) => throw new IOException($"unavailable {url} Authorization: Bearer SECRET");
        await Expect<IOException>(Probe);
        Check(fake.Arguments.Count == 2 && logs.Has("tier=small_failed") && logs.Has("tier=extended_failed"), "both failed tiers logged");
        Check(logs.Has("reason=io_error error_type=IOException") && logs.Has("cooldown_seconds=60"), "failure type, reason and default cooldown");
        clock.Advance(59);
        await Expect<InvalidOperationException>(Probe);
        Check(fake.Arguments.Count == 2 && logs.Has("retry_after_seconds=1"), "repeated calls skip both tiers without extending cooldown");
        fake.Probe = (_, _) => Task.FromResult(Info());
        request.MediaSource.Path = url + "&changed=1";
        await Probe();
        Check(fake.Arguments.Count == 3, "changed URL probes immediately");
        request.MediaSource.Path = url;
        clock.Advance(1);
        await Probe();
        await Probe();
        Check(fake.Arguments.Count == 5, "deadline allows retry, success clears failure");

        fake.Arguments.Clear();
        fake.Probe = (_, _) => Task.FromResult(new MediaInfo { MediaStreams = Streams() });
        await Expect<InvalidOperationException>(Probe);
        await Expect<InvalidOperationException>(Probe);
        Check(fake.Arguments.Count == 2 && logs.Has("reason=missing_duration"), "two unusable results enter cooldown");
        clock.Advance(60);
        fake.Arguments.Clear();
        fake.Probe = (_, _) => fake.Arguments.Count == 1 ? throw new HttpRequestException("secret", null, System.Net.HttpStatusCode.Forbidden) : Task.FromResult(Info());
        await Probe();
        await Probe();
        Check(fake.Arguments.Count == 3 && logs.Has("reason=http_403"), "extended success does not start cooldown");

        using (var cancelled = new CancellationTokenSource())
        {
            fake.Arguments.Clear();
            fake.Probe = (_, _) =>
            {
                if (fake.Arguments.Count == 1) return Task.FromResult(new MediaInfo());
                cancelled.Cancel();
                throw new IOException("killed process");
            };
            await Expect<OperationCanceledException>(() => encoder.GetMediaInfo(request, cancelled.Token));
            fake.Probe = (_, _) => Task.FromResult(Info());
            await Probe();
            Check(fake.Arguments.Count == 3 && logs.Has("reason=caller_cancelled"), "caller cancellation reported as I/O failure never starts cooldown");
        }

        fake.Arguments.Clear();
        fake.Probe = async (_, token) => { await Task.Delay(5000, token); return Info(); };
        await Expect<OperationCanceledException>(Probe);
        await Expect<InvalidOperationException>(Probe);
        Check(fake.Arguments.Count == 2 && logs.Has("reason=timeout"), "tier deadlines are distinguished from caller cancellation");
        clock.Advance(60);
        fake.Arguments.Clear();
        var release = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        fake.Probe = async (_, _) => { await release.Task; throw new InvalidOperationException("ffprobe failed - streams and format are both null."); };
        var pending = Enumerable.Range(0, 8).Select(_ => Expect<InvalidOperationException>(Probe)).ToArray();
        using (var waiting = new CancellationTokenSource())
        {
            var queued = encoder.GetMediaInfo(request, waiting.Token);
            waiting.Cancel();
            await Expect<OperationCanceledException>(() => queued);
        }
        release.SetResult();
        await Task.WhenAll(pending);
        Check(fake.Arguments.Count == 2, "concurrent encoder requests share only one failed round");
        Check(logs.Has("reason=no_streams_or_format") && logs.Has("gateway_dns=resolved"), "generic ffprobe failure includes a separate DNS result");
        clock.Advance(60);

        // Jellyfin catches a provider failure, updates DateLastRefreshed and
        // can still return previously persisted streams.
        var managerInner = DispatchProxy.Create<IMediaSourceManager, FakeSources>();
        var sources = (FakeSources)(object)managerInner;
        var manager = ServiceProxy<IMediaSourceManager>.Wrap(managerInner, policy);
        var path = Path.Combine(root, "failed.strm");
        File.WriteAllText(path, url);
        var item = new FixtureVideo { Id = Guid.NewGuid(), Path = path, RunTimeTicks = 123, DateLastRefreshed = DateTime.UtcNow.AddDays(-2) };
        var marker = Path.Combine(root, "refresh", item.Id.ToString("N"));
        Directory.CreateDirectory(Path.GetDirectoryName(marker)!);
        File.WriteAllText(marker, "");
        Task<IReadOnlyList<MediaSourceInfo>> Playback() => manager.GetPlaybackMediaSources(item, null!, true, true, CancellationToken.None);
        fake.Arguments.Clear();
        fake.Probe = (_, _) => throw new IOException("unreachable");
        sources.Resolve = async probe =>
        {
            if (!probe) return [new MediaSourceInfo()];
            try { await Probe(); }
            catch (IOException) { }
            item.DateLastRefreshed = DateTime.UtcNow;
            return [Info()];
        };
        await Task.WhenAll(Enumerable.Range(0, 8).Select(_ => Playback()));
        Check(sources.Probes.Count == 8 && sources.Probes.Count(p => p) == 1 && fake.Arguments.Count == 2, "cooldown returns each caller's own sources without probing incomplete metadata");
        Check(logs.Has("mode=probe_failed") && !File.Exists(statePath) && File.Exists(marker), "swallowed failure never stamps stale data or consumes marker");
        clock.Advance(2);
        File.SetLastWriteTimeUtc(marker, clock.GetUtcNow().UtcDateTime);
        await Playback();
        await Playback();
        Check(fake.Arguments.Count == 4 && File.Exists(marker), "touching the pending marker overrides cooldown once");
        clock.Advance(60);
        fake.Probe = (_, _) => Task.FromResult(Info());
        await Playback();
        Check(fake.Arguments.Count == 5 && !File.Exists(marker) && File.Exists(statePath), "successful retry records metadata and clears marker");

        // A first-ever refresh can leave apparently fresh item metadata
        // despite the provider failing. It must still retry after cooldown.
        item.Id = Guid.NewGuid();
        item.DateLastRefreshed = DateTime.UtcNow.AddDays(-2);
        fake.Arguments.Clear();
        fake.Probe = (_, _) => throw new IOException("failure");
        var previousIndex = File.ReadAllText(statePath);
        await Playback();
        File.SetLastWriteTimeUtc(path, clock.GetUtcNow().AddHours(1).UtcDateTime);
        await Playback();
        Check(fake.Arguments.Count == 2 && File.ReadAllText(statePath) == previousIndex, "a future remote mtime cannot disable cooldown or update metadata");
        clock.Advance(60);
        File.SetLastWriteTimeUtc(path, DateTime.UtcNow.AddMinutes(-2));
        Check(item.DateLastRefreshed >= File.GetLastWriteTimeUtc(path), "provider has set a fresh item date despite failure");
        fake.Probe = (_, _) => Task.FromResult(Info());
        await Playback();
        Check(fake.Arguments.Count == 3 && File.ReadAllText(statePath).Contains(item.Id.ToString("N")), "expired failure forces real retry instead of stale bootstrap");

        fake.Arguments.Clear();
        fake.Probe = (_, _) => throw new IOException("unavailable");
        await Expect<IOException>(Probe);
        clock.Advance(1);
        File.SetLastWriteTimeUtc(path, clock.GetUtcNow().UtcDateTime);
        fake.Probe = (_, _) => Task.FromResult(Info());
        await Playback();
        Check(fake.Arguments.Count == 3, "updating the STRM while cooling permits a new probe");

        options.ProbeFailureCooldownSeconds = 0;
        File.WriteAllText(optionsPath, JsonSerializer.Serialize(options));
        using var noCooldown = new PlaybackPolicy(optionsPath, Path.Combine(root, "zero", "state.json"), logs, clock);
        encoder = ServiceProxy<IMediaEncoder>.Wrap(inner, noCooldown);
        fake.Arguments.Clear();
        fake.Probe = (_, _) => throw new IOException("failure");
        await Expect<IOException>(Probe);
        await Expect<IOException>(Probe);
        Check(fake.Arguments.Count == 4, "zero disables cooldown");
        foreach (var invalid in new[] { -1, 3601 })
        {
            options.ProbeFailureCooldownSeconds = invalid;
            File.WriteAllText(optionsPath, JsonSerializer.Serialize(options));
            using var bad = new PlaybackPolicy(optionsPath, statePath, logs, clock);
            Check(!bad.Options.Enabled, "out-of-range cooldown disables invalid policy");
        }
        Check(!logs.Has("PRIVATE") && !logs.Has("SECRET") && !logs.Has("sig=") && !logs.Has("http://") && !File.ReadAllText(statePath).Contains("sig="), "no signed URL, headers or raw exception in diagnostics or metadata");
    }
}
