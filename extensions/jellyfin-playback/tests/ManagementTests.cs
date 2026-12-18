using System.Reflection;
using System.Text.Json;
using DirectPlayback;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Library;
using MediaBrowser.Controller.MediaEncoding;
using MediaBrowser.Model.Dlna;
using MediaBrowser.Model.Dto;
using MediaBrowser.Model.MediaInfo;
using Microsoft.AspNetCore.Mvc;
using Microsoft.Extensions.Logging.Abstractions;
using static PolicyTests;

public class FakeLibrary : DispatchProxy
{
    public Dictionary<Guid, BaseItem> Library { get; } = new();
    protected override object? Invoke(MethodInfo? method, object?[]? args)
    {
        if (method!.Name == "GetItemById" && args![0] is Guid id) return Library.GetValueOrDefault(id);
        throw new NotSupportedException(method.Name);
    }
}

public static class ManagementTests
{
    private sealed class Clock : TimeProvider
    {
        // Deliberately cross midnight locally while still on the same UTC day.
        private DateTimeOffset _now = new(2030, 2, 27, 15, 58, 0, TimeSpan.Zero);
        public override TimeZoneInfo LocalTimeZone => TimeZoneInfo.CreateCustomTimeZone("Fixture", TimeSpan.FromHours(8), "Fixture", "Fixture");
        public override DateTimeOffset GetUtcNow() => _now;
        public override long GetTimestamp() => _now.Ticks;
        public override long TimestampFrequency => TimeSpan.TicksPerSecond;
        public void Advance(int seconds) => _now = _now.AddSeconds(seconds);
    }

    private static JsonElement Body(ActionResult value)
    {
        var result = (JsonResult)value;
        return JsonSerializer.SerializeToElement(result.Value, (JsonSerializerOptions)result.SerializerSettings!);
    }

    public static async Task Run(string root)
    {
        var clock = new Clock();
        var optionsPath = Path.Combine(root, "policy.json");
        var metadata = Path.Combine(root, "metadata.json");
        var defaults = new PolicyOptions { StrmRoots = [root], GatewayOrigins = ["http://localhost:9096"] };
        File.WriteAllText(optionsPath, JsonSerializer.Serialize(defaults));
        var item = new FixtureVideo { Id = Guid.NewGuid(), Path = Path.Combine(root, "风景 (2026).strm"), RunTimeTicks = 123 };
        var old = new FixtureVideo { Id = Guid.NewGuid(), Path = Path.Combine(root, "旧记录.strm"), RunTimeTicks = 123 };
        var library = DispatchProxy.Create<ILibraryManager, FakeLibrary>();
        var records = ((FakeLibrary)(object)library).Library;
        records.Add(item.Id, item);
        records.Add(old.Id, old);
        var now = clock.GetUtcNow().UtcDateTime;
        File.WriteAllText(metadata, JsonSerializer.Serialize(new Dictionary<string, MetadataStamp>
        {
            [old.Id.ToString("N")] = new("old", now.AddHours(-25))
        }));
        const string url = "http://localhost:9096/direct/movie?sig=NEVER-SHOW";
        File.WriteAllText(item.Path, url);
        File.WriteAllText(old.Path, url + "other");
        PlaybackPolicy NewPolicy() => new(optionsPath, metadata, NullLogger<PlaybackPolicy>.Instance, clock);
        ProbeSettings settings;
        using (var policy = NewPolicy())
        {
            var managerInner = DispatchProxy.Create<IMediaSourceManager, FakeSources>();
            var sources = (FakeSources)(object)managerInner;
            var manager = ServiceProxy<IMediaSourceManager>.Wrap(managerInner, policy);
            var controller = new PlaybackController(policy, library, manager);
            JsonElement Status(string filter = "all", string? q = null, int page = 1, int size = 15) =>
                Body(controller.Status(filter, q, page, size));
            JsonElement Media(string filter = "all", string? q = null) => Status(filter, q).GetProperty("media");
            var first = Status();
            Check(first.GetProperty("version").GetString() == "0.2.0.0" && first.GetProperty("enabled").GetBoolean(), "runtime version and active policy");
            Check(first.GetProperty("today").GetProperty("hit_rate").ValueKind == JsonValueKind.Null &&
                first.GetProperty("today").GetProperty("average_ms").ValueKind == JsonValueKind.Null, "no fabricated metrics before playback");
            Check(controller.Status(size: 101) is BadRequestResult && controller.Status("other") is BadRequestResult &&
                controller.Status(page: 0) is BadRequestResult, "bounded status filters");
            Check(Media("cached","旧记录").GetProperty("items")[0].GetProperty("status").GetString() == "expired", "legacy title lookup preserves expiry");
            Check(Media(q: item.Id.ToString()).GetProperty("items")[0].GetProperty("status").GetString() == "unprobed", "known GUID can be probed before first playback");
            Check(await controller.Reprobe(Guid.NewGuid(), default) is NotFoundResult, "unknown item cannot be probed");
            var gate = policy.ItemLocks.GetOrAdd(item.Id, _ => new SemaphoreSlim(1, 1));
            await gate.WaitAsync();
            try { Check(await controller.Clear(item.Id, default) is ConflictResult, "clear cannot interrupt playback"); }
            finally { gate.Release(); }

            settings = JsonSerializer.Deserialize<ProbeSettings>(first.GetProperty("settings"))!;
            var previous = File.ReadAllText(optionsPath);
            Check(controller.UpdateSettings(settings with { InitialTimeoutSeconds = 81 }) is BadRequestResult &&
                controller.UpdateSettings(settings with { ExtendedProbeBytes = 1 }) is BadRequestResult &&
                controller.UpdateSettings(settings with { MetadataMaxAgeHours = 169 }) is BadRequestResult &&
                File.ReadAllText(optionsPath) == previous, "invalid settings leave config unchanged");
            settings = settings with { InitialProbeBytes = 4000000, ProbeFailureCooldownSeconds = 10, MetadataMaxAgeHours = 48 };
            Check(controller.UpdateSettings(settings) is JsonResult && policy.Options.InitialProbeBytes == 4000000 &&
                policy.Options.StrmRoots.SequenceEqual(defaults.StrmRoots) && policy.Options.GatewayOrigins.SequenceEqual(defaults.GatewayOrigins),
                "live settings preserve scope");
            Check(Media("cached").GetProperty("items")[0].GetProperty("status").GetString() == "cached", "validity changes take effect on existing stamps");

            var inner = DispatchProxy.Create<IMediaEncoder, FakeEncoder>();
            var fake = (FakeEncoder)(object)inner;
            var encoder = ServiceProxy<IMediaEncoder>.Wrap(inner, policy);
            var request = new MediaInfoRequest { MediaSource = new() { Path = url, Protocol = MediaProtocol.Http }, MediaType = DlnaProfileType.Video };
            fake.Probe = (_, _) => fake.Arguments.Count == 1 ? Task.FromResult(new MediaInfo()) : throw new IOException("NEVER-SHOW");
            sources.Resolve = async probe =>
            {
                if (probe) await encoder.GetMediaInfo(request, CancellationToken.None);
                return [Info()];
            };
            async Task<JsonElement> Probe() => Body(await controller.Reprobe(item.Id, default));
            Task Playback() => manager.GetPlaybackMediaSources(item, null!, true, true, CancellationToken.None);
            Check(!(await Probe()).GetProperty("ok").GetBoolean() && fake.Arguments[0].Contains("-probesize 4000000"), "manual action actually runs updated probe");
            var failed = Media("failed","风景");
            var row = failed.GetProperty("items")[0];
            Check(row.GetProperty("reason").GetString() == "io_error" && row.GetProperty("initial_reason").GetString() == "missing_streams" &&
                row.GetProperty("error_type").GetString() == "IOException" && row.GetProperty("retry_after_seconds").GetInt32() == 10,
                "specific tier reasons and cooldown available");
            Check(!Status().ToString().Contains("NEVER-SHOW") && !Status().ToString().Contains(root), "no URL, raw errors or paths in panel");
            Check(Status(page: 2, size: 1).GetProperty("media").GetProperty("items")[0].GetProperty("title").GetString() == "旧记录",
                "failure first with stable pagination");
            clock.Advance(9);
            await Playback();
            Check(Media("cooling").GetProperty("items")[0].GetProperty("retry_after_seconds").GetInt32() == 1 &&
                fake.Arguments.Count == 2, "skip never extends countdown");
            clock.Advance(1);
            Check(Media("cooling").GetProperty("total").GetInt32() == 0 && Media("failed").GetProperty("total").GetInt32() == 1,
                "expired cooldown stays listed until success");
            await Probe();
            fake.Probe = (_, _) => Task.FromResult(Info());
            Check((await Probe()).GetProperty("ok").GetBoolean() && Media("failed").GetProperty("total").GetInt32() == 0,
                "manual retry during cooldown clears failure");
            await Playback();
            var day = Status().GetProperty("today");
            Check(day.GetProperty("probes").GetInt64() == 5 && day.GetProperty("reuses").GetInt64() == 1 &&
                day.GetProperty("skipped").GetInt64() == 1 && day.GetProperty("failures").GetInt64() == 2 &&
                day.GetProperty("hit_rate").GetDouble() == 25 && day.GetProperty("average_ms").GetDouble() >= 0,
                "hit rate counts requests while average counts tiers");
            fake.Probe = (_, _) => throw new IOException("fixture");
            await Probe();
            request.MediaSource.Path += "&changed=1";
            File.WriteAllText(item.Path, request.MediaSource.Path);
            fake.Probe = (_, _) => Task.FromResult(Info());
            await Playback();
            Check(Media("failed").GetProperty("total").GetInt32() == 0, "new source removes previous failure");
            sources.Resolve = _ => Task.FromResult<IReadOnlyList<MediaSourceInfo>>([]);
            Check((await Probe()).GetProperty("reason").GetString() == "missing_source", "incomplete provider surfaced without an ffprobe attempt");
            sources.Resolve = _ => throw new IOException("NEVER-SHOW");
            Check((await Probe()).GetProperty("reason").GetString() == "provider_error", "failure before the encoder is listed");
            Check(Body(await controller.Clear(item.Id, default)).GetProperty("ok").GetBoolean() &&
                Body(await controller.Clear(item.Id, default)).GetProperty("ok").GetBoolean() &&
                Media().GetProperty("cached").GetInt32() == 1 && Media().GetProperty("failed").GetInt32() == 0,
                "clear removes only one item, is idempotent and releases cooldown");
        }

        using var restored = NewPolicy();
        Check(restored.Options.MetadataMaxAgeHours == settings.MetadataMaxAgeHours &&
            !restored.CanReuse(item.Id, restored.Snapshot(item.Path)!, now, true), "settings and clear marker survive restart");
        var again = new PlaybackController(restored, library, null!);
        var saved = Body(again.Status()).GetProperty("today");
        Check(saved.GetProperty("reuses").GetInt64() == 1 && saved.GetProperty("probes").GetInt64() == 8, "daily counters survive clean shutdown");
        clock.Advance(120);
        var next = Body(again.Status()).GetProperty("today");
        Check(next.GetProperty("date").GetString() == "2030-02-28" && next.GetProperty("probes").GetInt64() == 0 &&
            next.GetProperty("hit_rate").ValueKind == JsonValueKind.Null && next.GetProperty("average_ms").ValueKind == JsonValueKind.Null,
            "resets at local midnight");
    }
}
