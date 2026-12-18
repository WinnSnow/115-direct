using System.Diagnostics;
using System.Text.Json;
using MediaBrowser.Common.Api;
using MediaBrowser.Controller.Library;
using Microsoft.AspNetCore.Authorization;
using Microsoft.AspNetCore.Mvc;

namespace DirectPlayback;

[ApiController]
[Route("DirectPlayback")]
[Authorize(Policy = Policies.RequiresElevation)]
[ResponseCache(NoStore = true, Location = ResponseCacheLocation.None)]
public sealed class PlaybackController(PlaybackPolicy policy, ILibraryManager library, IMediaSourceManager sources) : ControllerBase
{
    private static readonly JsonSerializerOptions JsonOptions = new() { PropertyNamingPolicy = JsonNamingPolicy.SnakeCaseLower };
    private static readonly HttpClient Gateway = new(new SocketsHttpHandler
    {
        AllowAutoRedirect = false, UseCookies = false, UseProxy = false, PooledConnectionLifetime = TimeSpan.FromSeconds(30)
    }) { Timeout = TimeSpan.FromSeconds(4), MaxResponseContentBufferSize = 4096 };

    private static JsonResult Result(object body) => new(body, JsonOptions);

    [HttpGet("Status")]
    public ActionResult Status([FromQuery] string filter = "all", [FromQuery] string? q = null,
        [FromQuery] int page = 1, [FromQuery] int size = 20)
    {
        if (filter is not ("all" or "failed" or "cooling" or "cached") || page is < 1 or > 1000000
            || size is < 1 or > 100 || q?.Length > 128) return BadRequest();
        var options = policy.Options;
        return Result(new
        {
            Version = typeof(Plugin).Assembly.GetName().Version!.ToString(),
            options.Enabled, Today = policy.Statistics.Snapshot(),
            Settings = ProbeSettings.From(options),
            Media = policy.ListItems(library, filter, q?.Trim() ?? "", page, size)
        });
    }

    [HttpPut("Settings")]
    public ActionResult UpdateSettings([FromBody] ProbeSettings settings)
    {
        if (!policy.Options.Enabled) return Conflict();
        try { policy.Apply(settings); }
        catch (InvalidOperationException) { return BadRequest(); }
        catch (Exception error) when (error is IOException or UnauthorizedAccessException) { return StatusCode(507); }
        return Result(settings);
    }

    [HttpPost("Items/{id:guid}/Probe")]
    public Task<ActionResult> Reprobe(Guid id, CancellationToken cancellation) => Manage(id, false, cancellation);

    [HttpPost("Items/{id:guid}/Clear")]
    public Task<ActionResult> Clear(Guid id, CancellationToken cancellation) => Manage(id, true, cancellation);

    private async Task<ActionResult> Manage(Guid id, bool clear, CancellationToken cancellation)
    {
        if (!policy.Options.Enabled) return Conflict();
        var item = library.GetItemById(id);
        if (item is null || policy.Snapshot(item.Path) is not { } snapshot) return NotFound();
        var key = new ProbeKey(snapshot.SourceHash, item.MediaType.ToString() == "Audio");
        var gate = policy.ItemLocks.GetOrAdd(id, _ => new SemaphoreSlim(1, 1));
        if (!await gate.WaitAsync(0, cancellation).ConfigureAwait(false)) return Conflict();
        try { policy.RequestRefresh(id, key, clear); }
        catch (Exception error) when (error is IOException or UnauthorizedAccessException) { return StatusCode(507); }
        finally { gate.Release(); }
        if (clear) return Result(new { Ok = true, State = "cleared" });

        // Go through Jellyfin's normal provider chain so it persists actual
        // tracks. The marker forces a probe, even during an existing cooldown.
        try
        {
            await sources.GetPlaybackMediaSources(item, null!, true, false, cancellation).ConfigureAwait(false);
        }
        catch (Exception error) when (error is not OutOfMemoryException && !cancellation.IsCancellationRequested)
        {
            // The encoder recorded the safe diagnostic. Never send raw exception text.
            return Failure(key);
        }
        return policy.RefreshComplete(id, snapshot) ? Result(new { Ok = true, State = "refreshed" }) : Failure(key);
    }

    private JsonResult Failure(ProbeKey key)
    {
        var failure = policy.Probes.LastFailure(key);
        return Result(new { Ok = false, State = "failed", Reason = failure?.Reason ?? "incomplete",
            GatewayDns = failure?.GatewayDns, RetryAfterSeconds = policy.Probes.RetryAfter(failure) });
    }

    [HttpPost("Connectivity")]
    public async Task<ActionResult> Connectivity(CancellationToken cancellation)
    {
        // Only the local operator's allowlist can select a target. Never
        // copy a Jellyfin authorization header, user cookie or signed URL.
        var checks = policy.Options.GatewayOrigins.Distinct(StringComparer.OrdinalIgnoreCase)
            .Select(origin => CheckGateway(origin, cancellation));
        return Result(new { Gateways = await Task.WhenAll(checks).ConfigureAwait(false) });
    }

    internal static async Task<GatewayCheck> CheckGateway(string origin, CancellationToken cancellation)
    {
        var watch = Stopwatch.StartNew();
        GatewayCheck Done(bool ok, string reason, int status = 0) =>
            new(origin, ok, reason, status, watch.ElapsedMilliseconds);
        try
        {
            using var response = await Gateway.GetAsync(new Uri(new Uri(origin), "/gateway/health"), cancellation).ConfigureAwait(false);
            var status = (int)response.StatusCode;
            if (status != 200) return Done(false, "http_error", status);
            using var json = JsonDocument.Parse(await response.Content.ReadAsByteArrayAsync(cancellation).ConfigureAwait(false));
            var ok = json.RootElement.ValueKind == JsonValueKind.Object && json.RootElement.TryGetProperty("status", out var value)
                && value.ValueKind == JsonValueKind.String && value.GetString() == "running";
            return Done(ok, ok ? "ok" : "invalid_health", status);
        }
        catch (OperationCanceledException) when (!cancellation.IsCancellationRequested) { return Done(false, "timeout"); }
        catch (HttpRequestException error)
        {
            return Done(false, error.HttpRequestError switch
            {
                HttpRequestError.NameResolutionError => "dns_failure",
                HttpRequestError.SecureConnectionError => "tls_failure",
                _ => "connection_failed"
            });
        }
        catch (JsonException) { return Done(false, "invalid_health", 200); }
    }
}

internal sealed record GatewayCheck(string Target, bool Ok, string Reason, int HttpStatus, long ElapsedMs);
