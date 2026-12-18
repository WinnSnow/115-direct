using System.Text.Json;
using System.Text.Json.Serialization;
using MediaBrowser.Controller.Entities;
using MediaBrowser.Controller.Library;

namespace DirectPlayback;

// Only numeric probe limits are editable over HTTP. The allowlists and
// master switch stay in the local Jellyfin configuration.
[JsonUnmappedMemberHandling(JsonUnmappedMemberHandling.Disallow)]
public sealed record ProbeSettings(
    [property: JsonPropertyName("initial_probe_bytes")] int InitialProbeBytes,
    [property: JsonPropertyName("initial_analyze_seconds")] int InitialAnalyzeSeconds,
    [property: JsonPropertyName("initial_timeout_seconds")] int InitialTimeoutSeconds,
    [property: JsonPropertyName("extended_probe_bytes")] int ExtendedProbeBytes,
    [property: JsonPropertyName("extended_analyze_seconds")] int ExtendedAnalyzeSeconds,
    [property: JsonPropertyName("extended_timeout_seconds")] int ExtendedTimeoutSeconds,
    [property: JsonPropertyName("metadata_max_age_hours")] int MetadataMaxAgeHours,
    [property: JsonPropertyName("probe_failure_cooldown_seconds"), JsonRequired] int ProbeFailureCooldownSeconds)
{
    internal static ProbeSettings From(PolicyOptions options) => new(
        options.InitialProbeBytes, options.InitialAnalyzeSeconds, options.InitialTimeoutSeconds,
        options.ExtendedProbeBytes, options.ExtendedAnalyzeSeconds, options.ExtendedTimeoutSeconds,
        options.MetadataMaxAgeHours, options.ProbeFailureCooldownSeconds);
}

internal sealed record ProbeRow(string? Id, string Title, string Status, DateTime? RefreshedUtc = null,
    string? Source = null, DateTime? FailedUtc = null, string? Reason = null, string? InitialReason = null,
    string? ErrorType = null, string? GatewayDns = null, double? ElapsedMs = null, int RetryAfterSeconds = 0);

internal sealed record ProbePage(int Total, int Cached, int Failed, int Cooling, ProbeRow[] Items);

public sealed partial class PlaybackPolicy
{
    private readonly string _optionsPath;
    private static readonly JsonSerializerOptions Pretty = new() { WriteIndented = true };

    internal static void SaveJson<T>(string path, T value, JsonSerializerOptions? options = null)
    {
        Directory.CreateDirectory(Path.GetDirectoryName(path)!);
        var temporary = path + ".tmp";
        File.WriteAllText(temporary, JsonSerializer.Serialize(value, options));
        File.Move(temporary, path, true);
    }

    internal void Apply(ProbeSettings settings)
    {
        lock (_stateLock)
        {
            var updated = Options with
            {
                InitialProbeBytes = settings.InitialProbeBytes, InitialAnalyzeSeconds = settings.InitialAnalyzeSeconds,
                InitialTimeoutSeconds = settings.InitialTimeoutSeconds, ExtendedProbeBytes = settings.ExtendedProbeBytes,
                ExtendedAnalyzeSeconds = settings.ExtendedAnalyzeSeconds, ExtendedTimeoutSeconds = settings.ExtendedTimeoutSeconds,
                MetadataMaxAgeHours = settings.MetadataMaxAgeHours, ProbeFailureCooldownSeconds = settings.ProbeFailureCooldownSeconds
            };
            updated.Validate();
            SaveJson(_optionsPath, updated, Pretty);
            _options = updated;
        }
    }

    internal static string ItemTitle(BaseItem item)
    {
        var title = Path.GetFileNameWithoutExtension(item.Path);
        if (string.IsNullOrWhiteSpace(title)) title = item.Name;
        return string.IsNullOrWhiteSpace(title) || title.Contains("://") || title.Contains("sig=", StringComparison.OrdinalIgnoreCase)
            ? item.Id.ToString("N") : title;
    }

    internal ProbePage ListItems(ILibraryManager library, string filter, string query, int page, int size)
    {
        var now = _clock.GetUtcNow().UtcDateTime;
        var cutoff = now.AddHours(-Options.MetadataMaxAgeHours);
        var rows = new Dictionary<string, ProbeRow>(StringComparer.OrdinalIgnoreCase);
        lock (_stateLock)
        {
            foreach (var (id, stamp) in _stamps)
                rows[id] = new(id, stamp.Title ?? "", stamp.RefreshedUtc < cutoff ? "expired" : "cached", stamp.RefreshedUtc);
        }

        var refreshDir = Path.GetDirectoryName(RefreshMarker(Guid.Empty))!;
        if (Directory.Exists(refreshDir))
        {
            foreach (var path in Directory.EnumerateFiles(refreshDir))
            {
                var id = Path.GetFileName(path);
                if (Guid.TryParseExact(id, "N", out _))
                    rows[id] = new(id, rows.GetValueOrDefault(id)?.Title ?? "", "pending");
            }
        }
        foreach (var (key, failure) in Probes.Failures().OrderBy(entry => entry.Value.Timestamp))
        {
            var retry = Probes.RetryAfter(failure);
            var id = failure.ItemId?.ToString("N");
            var previous = id is null ? null : rows.GetValueOrDefault(id);
            var title = failure.Title ?? previous?.Title ?? (id is null ? "未关联条目的后台探测" : "");
            rows[id ?? key.SourceHash + key.AudioOnly] = new(id, title, retry > 0 ? "cooling" : "failed",
                previous?.RefreshedUtc, key.LogId, failure.FailedUtc, failure.Reason, failure.InitialReason,
                failure.ErrorType, failure.GatewayDns, Math.Round(failure.ElapsedMs, 2), retry);
        }

        // For pre-upgrade stamps look up titles only for the current page.
        // Remember resolved names in memory, without extending the timestamp.
        ProbeRow WithTitle(ProbeRow row)
        {
            if (row.Title.Length != 0 || !Guid.TryParse(row.Id, out var id)) return row;
            var item = library.GetItemById(id);
            if (item is null) return row with { Title = "媒体条目已移除" };
            var title = ItemTitle(item);
            lock (_stateLock)
            {
                if (_stamps.TryGetValue(row.Id!, out var old) && old.Title is null)
                    _stamps[row.Id!] = old with { Title = title };
            }
            return row with { Title = title };
        }

        // Allow targeting a known library ID even before its first playback.
        if (Guid.TryParse(query, out var searchId))
        {
            query = searchId.ToString("N");
            if (!rows.ContainsKey(query) && library.GetItemById(searchId) is { } item && Snapshot(item.Path) is not null)
                rows[query] = new(query, ItemTitle(item), "unprobed");
        }

        var matching = rows.Values.Where(row => filter switch
        {
            "failed" => row.FailedUtc.HasValue,
            "cooling" => row.RetryAfterSeconds > 0,
            "cached" => row.Status is "cached" or "expired",
            _ => true
        });
        if (query.Length > 0)
            matching = matching.Select(WithTitle).Where(row => row.Title.Contains(query, StringComparison.OrdinalIgnoreCase)
                || row.Id?.Contains(query, StringComparison.OrdinalIgnoreCase) == true
                || row.Source?.Contains(query, StringComparison.OrdinalIgnoreCase) == true);
        var sorted = matching.OrderByDescending(row => row.FailedUtc)
            .ThenByDescending(row => row.Status == "pending").ThenByDescending(row => row.RefreshedUtc)
            .ThenBy(row => row.Id).ToArray();
        return new(sorted.Length, rows.Values.Count(row => row.Status is "cached" or "expired"),
            rows.Values.Count(row => row.FailedUtc.HasValue), rows.Values.Count(row => row.RetryAfterSeconds > 0),
            sorted.Skip((page - 1) * size).Take(size).Select(WithTitle).ToArray());
    }

    internal void RequestRefresh(Guid itemId, ProbeKey key, bool clear)
    {
        lock (_stateLock)
        {
            var marker = RefreshMarker(itemId);
            Directory.CreateDirectory(Path.GetDirectoryName(marker)!);
            File.WriteAllText(marker, "");
            if (clear && _stamps.Remove(itemId.ToString("N"), out var previous))
            {
                try { SaveJson(_statePath, _stamps); }
                catch
                {
                    _stamps[itemId.ToString("N")] = previous;
                    throw;
                }
            }
            // Force a fresh probe even if Jellyfin's persisted tracks look
            // usable. Leaving the marker on disk also covers a server restart.
            Probes.ClearItem(itemId, key);
        }
    }

    internal bool RefreshComplete(Guid itemId, SourceSnapshot snapshot)
    {
        lock (_stateLock)
            return !File.Exists(RefreshMarker(itemId)) && _stamps.GetValueOrDefault(itemId.ToString("N"))?.Fingerprint == snapshot.Fingerprint;
    }
}
