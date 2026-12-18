using System.Text.Json;
using Microsoft.Extensions.Logging;

namespace DirectPlayback;

internal sealed record ProbeDay(DateOnly Date, DateTimeOffset Since, string TimeZone,
    long Probes = 0, long Reuses = 0, long Refreshes = 0, long Skipped = 0, long Failures = 0, double TotalMs = 0)
{
    // One playback refresh may launch both tiers. Count it once in the hit rate.
    public double? HitRate => Reuses + Refreshes == 0 ? null : Math.Round(100d * Reuses / (Reuses + Refreshes), 2);
    public double? AverageMs => Probes == 0 ? null : Math.Round(TotalMs / Probes, 2);
}

internal sealed class ProbeStatistics : IDisposable
{
    private readonly object _lock = new();
    private readonly string _path;
    private readonly TimeProvider _clock;
    private readonly ILogger _logger;
    private readonly ITimer _timer;
    private ProbeDay _day;
    private bool _dirty;

    public ProbeStatistics(string path, TimeProvider clock, ILogger logger)
    {
        _path = path;
        _clock = clock;
        _logger = logger;
        _day = NewDay();
        try
        {
            if (File.Exists(path) && JsonSerializer.Deserialize<ProbeDay>(File.ReadAllText(path)) is { } saved
                && saved.Date == _day.Date && saved.TimeZone == _day.TimeZone)
                _day = saved;
        }
        catch (Exception error) when (error is IOException or UnauthorizedAccessException or JsonException)
        {
            _logger.LogWarning("115 Direct daily counters reset: {ErrorType}", error.GetType().Name);
        }
        _timer = clock.CreateTimer(_ => Flush(), null, Timeout.InfiniteTimeSpan, Timeout.InfiniteTimeSpan);
    }

    private ProbeDay NewDay()
    {
        var now = _clock.GetLocalNow();
        return new(DateOnly.FromDateTime(now.Date), now, _clock.LocalTimeZone.Id);
    }

    private ProbeDay Current()
    {
        if (_day.Date != DateOnly.FromDateTime(_clock.GetLocalNow().Date)) _day = NewDay();
        return _day;
    }

    public ProbeDay Snapshot() { lock (_lock) return Current(); }

    private void Update(Func<ProbeDay, ProbeDay> apply)
    {
        lock (_lock)
        {
            _day = apply(Current());
            // Coalesce writes for concurrent playback requests. Flush on clean shutdown too.
            if (!_dirty) _timer.Change(TimeSpan.FromSeconds(3), Timeout.InfiniteTimeSpan);
            _dirty = true;
        }
    }

    public void Probe(double elapsedMs, bool failedRound) => Update(day => day with
    {
        Probes = day.Probes + 1, TotalMs = day.TotalMs + elapsedMs, Failures = day.Failures + (failedRound ? 1 : 0)
    });

    public void Playback(bool reused) => Update(day => reused
        ? day with { Reuses = day.Reuses + 1 } : day with { Refreshes = day.Refreshes + 1 });

    public void Skipped() => Update(day => day with { Skipped = day.Skipped + 1 });

    private void Flush()
    {
        lock (_lock)
        {
            if (!_dirty) return;
            try { PlaybackPolicy.SaveJson(_path, _day); }
            catch (Exception error) when (error is IOException or UnauthorizedAccessException)
            {
                _logger.LogWarning("115 Direct daily counters save failed: {ErrorType}", error.GetType().Name);
            }
            _dirty = false;
        }
    }

    public void Dispose()
    {
        _timer.Dispose();
        Flush();
    }
}
