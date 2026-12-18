# Jellyfin 播放探测优化

本扩展修复 Jellyfin 12.1 对 STRM 在每次 PlaybackInfo 请求中强制刷新媒体信息的问题。等待发生在 Jellyfin 内部，因此扩展安装在 Jellyfin 的持久化插件目录。115 Direct 网关继续使用原来的服务器地址和播放地址。

## 探测策略

1. **复用有效媒体信息**：只处理指定目录、指定网关来源、带项目签名的 STRM。文件路径、修改时间、长度、内容共同生成 SHA-256 指纹；指纹未变、视频尺寸/主音轨/时长有效、验证时间在 24 小时内时，调用 Jellyfin 原服务但关闭本次重复探测。同一条目的并发请求合并刷新，之后每个请求分别生成播放响应。
2. **缩小必要的探测**：优先使用 5,000,000 字节采样、5 秒分析上限、12 秒执行超时；失败或主媒体信息不足时，扩大为 20,000,000 字节、10 秒分析上限、20 秒执行超时，最多两档。保留原来的请求头、协议、章节提取和媒体信息归一化。取消/超时会终止本次启动的 ffprobe，不影响其他探测进程。
3. **失败后冷却**。同一签名 URL、同一媒体类型的两档探测都失败或信息不足时，默认等 60 秒再允许重试。冷却期间 PlaybackInfo 仍由 Jellyfin 为每个请求生成，缺少轨道也不会触发补探。直接调用编码器的后台扫描会快速返回冷却错误。用户取消、第二档成功都不会触发冷却。

采样大小和分析时长是上限，不代表必然读取这么多数据或等待这么久。额外 av3a 音轨缺少编码识别时，只要主视频、其他音轨和时长可用，就不再反复扩大采样；扩展保留该音轨，不改变编码或客户端解码能力。

扩展通过 DI 装饰 `IMediaSourceManager` 和 `IMediaEncoder`，原有用户检查、设备配置、音轨处理和会话生成仍由 Jellyfin 执行，不缓存 PlaybackInfo 响应或用户令牌，不修改 Jellyfin 程序文件。

## 播放探测管理

升级 115 Direct 管理台并安装 **115 Direct Playback 0.2.0.0** 后，用管理员账号进入 **系统设置 → Jellyfin 与 302 → 播放探测**。也可以在管理台打开 `/settings/jellyfin?panel=probes`。在“连接与 302”保存 Jellyfin 原始后端地址和 API Key。管理台通过服务端调用插件，无需在浏览器填写插件密钥。

页面显示正在运行的插件版本、在线状态和优化开关，每 15 秒更新一次，切到后台时暂停刷新。旧版插件缺少管理接口时，管理台会从 Jellyfin 插件列表读取已安装版本，提示升级或检查启用状态。

| 今日指标 | 统计方式 |
| --- | --- |
| 探测次数 | 每次执行 ffprobe 计 1 次。小采样后又执行扩大采样，共计 2 次。失败和取消也计入执行次数。 |
| 信息复用 | 命中有效媒体信息且返回的媒体源通过检查时计 1 次。 |
| 缓存命中率 | 复用次数 ÷（复用次数 + 刷新请求数）。一次刷新即使执行两档也只计 1 次，冷却跳过单列。 |
| 平均探测耗时 | 各档 ffprobe 执行时间总和 ÷ 探测次数，单位为毫秒，含失败耗时。没有样本时显示“—”。 |

按 Jellyfin 本地日期统计。展开“统计口径与当前参数”可以查看起算时间。插件把当天累计值写入 `/config/data/115-direct-playback/daily.json`，每次有变更后约 3 秒合并写入，正常停止时同步写入，跨日自动归零。首次启用从当时开始统计。

### 查找和处理单部影片

1. 选择“探测失败”或“冷却中”。失败记录优先显示。可以搜索已记录的片名、条目 ID 或来源摘要。在“全部记录”中输入完整 Jellyfin 条目 ID，也能查到尚未探测的项目 STRM。
2. 展开详情查看失败时间、两档原因、异常类型、网关 DNS 结果和剩余冷却秒数。冷却到期后显示“可重试”。当天失败轮数会保留，当前故障列表会在成功或清缓存后更新。
3. **重新探测**立即调用 Jellyfin 媒体源服务，允许管理员在冷却期内手动重试。成功后更新验证记录，失败后展示最新结果。
4. **清缓存**确认后只清除该条目的插件验证记录及对应来源的失败状态，写入一次性刷新标记，下次播放重新探测。影片文件、Jellyfin 已存的轨道信息和观看进度保留。清缓存不会立即请求远端媒体。

只看到来源摘要的后台探测还没有关联到 Jellyfin 条目。关联后才显示单片操作。失败及冷却记录保存在内存中，Jellyfin 重启时重置。

网关按来源摘要和末档执行时间关联最近的后台请求，最多保留 4096 条脱敏结果。匹配时详情还会显示网关 HTTP 状态、失败阶段和已知的 CDN 检测状态。HTTP 302 表示已返回直链，后续读取仍可能失败。关联过程不发起额外媒体请求。

### 双向检测和在线调整

点击 **双向检测**，网关先使用保存的 API Key 请求 Jellyfin 的 `/System/Info`。成功后由 Jellyfin 插件从自身网络访问每个 `GatewayOrigins` 的 `/gateway/health`，校验 HTTP 200 和 `status=running`。两方向分别显示目标、耗时和结果。正向失败时，反向显示未执行。反向请求不携带 Jellyfin 凭据或 Cookie，不跟随重定向。

点击 **探测参数 → 保存并生效**，更新两档采样大小、分析时长、执行超时、媒体信息有效期和失败冷却时间。保存时先校验再原子替换配置文件，下一轮探测使用新预算，正在进行的两档沿用原预算。有效期和冷却调整也作用于已有记录。

- 采样范围为 32,768–100,000,000 字节，分析时长 1–30 秒。扩大采样的字节数和分析时长须分别大于等于小采样值。
- 每档超时至少 1 秒，两档合计最多 90 秒。媒体信息有效期 1–168 小时，失败冷却 0–3600 秒。
- 仅管理员可以使用此面板。管理台写入需要 CSRF 校验。迁移只读模式允许查看和双向检测。Jellyfin 端的 `/DirectPlayback` 管理接口要求提升权限。

## 编译与验证

需要 .NET 10 SDK，以及**实际运行的 Jellyfin 12.1** 安装目录中的程序集。下面的命令在仓库根目录执行：

```bash
JELLYFIN_CONTAINER=115-direct-jellyfin
BUILD_ROOT=/var/tmp/115-direct-playback-build
mkdir -p "$BUILD_ROOT/jellyfin" "$BUILD_ROOT/package"
docker cp "$JELLYFIN_CONTAINER:/jellyfin/." "$BUILD_ROOT/jellyfin/"
dotnet build extensions/jellyfin-playback/DirectPlayback.csproj -c Release \
  -p:JellyfinDir="$BUILD_ROOT/jellyfin" -o "$BUILD_ROOT/package"
dotnet run --project extensions/jellyfin-playback/tests/PolicyTests.csproj \
  -p:JellyfinDir="$BUILD_ROOT/jellyfin"
cp extensions/jellyfin-playback/meta.json "$BUILD_ROOT/package/"
```

测试覆盖范围边界、指纹变化、过期、未知附加音轨、回退、取消及子进程清理、并发合并、强制刷新、错误日志脱敏、失败冷却与到期重试、单片管理、配置校验、统计持久化和本地午夜归零。

## 安装

GitHub Actions 的 `CI` 流程会编译并测试扩展，成功后提供 `jellyfin-playback-12.1` 构建产物，其中包含插件 DLL、清单和本说明。使用其他 Jellyfin 版本时，按上面的步骤针对实际安装目录重新编译。

先备份 Jellyfin 配置和数据库。升级时停止 Jellyfin，将旧插件目录移到 `/config/plugins` 以外，再将 `DirectPlayback.dll`、`meta.json` 放入 `/config/plugins/115 Direct Playback_0.2.0.0/`，启动 Jellyfin。保留现有配置文件和媒体信息索引。插件目录使用持久化挂载。检查启动日志中是否包含以下两行。

```text
Loaded plugin: "115 Direct Playback" "0.2.0.0"
115 Direct playback policy enabled=True ...
```

手动安装后，若 Jellyfin 插件详情页提示“从存储库获取插件详情时发生错误”，请检查已启用的插件仓库是否收录了 115 Direct Playback。Jellyfin 会单独查询仓库里的介绍和升级信息。插件状态为 `Active` 且管理台“播放探测”显示在线时，缺少仓库详情不影响探测和复用。只安装了本地文件时，可按上面的步骤手动升级。

不要将 Jellyfin 依赖 DLL 一并安装到插件目录。升级 Jellyfin 后需要重新编译并验证服务签名、探测参数和取消行为；编码器接口不匹配时，扩展记录警告并使用原编码器。

卸载时停止 Jellyfin，移走该插件目录后再启动。原有媒体信息、STRM、用户数据均不需要删除。

## 配置与失效

首次启动生成 `/config/plugins/configurations/115-direct-playback.json`。管理台可以在线修改数值参数。手工修改文件、优化开关或白名单后重启 Jellyfin。

```json
{
  "Enabled": true,
  "StrmRoots": ["/media/115-strm"],
  "GatewayOrigins": ["http://direct:9096"],
  "InitialProbeBytes": 5000000,
  "InitialAnalyzeSeconds": 5,
  "InitialTimeoutSeconds": 12,
  "ExtendedProbeBytes": 20000000,
  "ExtendedAnalyzeSeconds": 10,
  "ExtendedTimeoutSeconds": 20,
  "ProbeFailureCooldownSeconds": 60,
  "MetadataMaxAgeHours": 24
}
```

`StrmRoots` 使用 Jellyfin **容器内路径**，`GatewayOrigins` 使用 STRM 文件实际写入的来源地址。其他来源、本地媒体和非项目 STRM 保持原处理。`Enabled=false` 关闭优化。配置无效时记录错误并保留 Jellyfin 原有处理。

`ProbeFailureCooldownSeconds` 取值 0–3600，0 关闭冷却，旧配置缺少该项时使用 60 秒。冷却从最后一档失败时开始，期间的请求不会延长它。到期后由下一次请求触发重试。更换 URL、更新 STRM 修改时间或重新触碰刷新标记可提前重试。失败记录只在进程内保存，最多 4096 条，成功后清除对应记录，重启后重置。

指纹、条目标题及验证时间存放于 `/config/data/115-direct-playback/metadata.json`，不保存签名 URL 或令牌。首次加载可以使用 Jellyfin 已持久化、刷新时间晚于 STRM 修改时间的有效信息。复用不会延长有效期。

STRM 变化、信息不足或验证超过有效期（默认 24 小时）会自动重新探测。若远端文件变更而 STRM 内容和属性均未变化，可在管理台点击“重新探测”。Jellyfin 12.1 的普通“刷新元数据”不一定开启远端媒体探测，也可以用以下命令为单个条目设置一次性标记，无需重启。

```bash
JELLYFIN_ITEM_ID=替换为条目的32位ID
docker exec 115-direct-jellyfin mkdir -p /config/data/115-direct-playback/refresh
docker exec 115-direct-jellyfin touch "/config/data/115-direct-playback/refresh/$JELLYFIN_ITEM_ID"
```

条目 ID 使用 32 位无连字符 GUID。下次 PlaybackInfo 将重新探测；成功取得可用信息后清除标记，失败时保留标记。

## 定位失败

在 Jellyfin 日志中按 `115 Direct probe` 和 `source` 查找同一轮探测。`source` 是 URL 的 SHA-256 前 12 位。插件记录错误类型和固定原因代码，省略原始异常文本、请求头和签名 URL。ffprobe 自身的标准错误输出可能包含完整地址，分享容器日志前请先脱敏。

| 日志字段 | 含义 |
| --- | --- |
| `reason=no_streams_or_format` | Jellyfin 收到的流和容器信息均为空。第二档也报此错时，插件单独检查网关 DNS，最多等 500 毫秒，不额外请求媒体。 |
| `gateway_dns=TryAgain` / `HostNotFound` / `timeout` | 网关域名暂时解析失败、找不到主机或查询超时。`resolved` 只表示当前能解析，仍需核对网关请求日志。 |
| `reason=timeout` / `caller_cancelled` | 前者是探测超时，后者是调用方取消。 |
| `reason=missing_duration` / `missing_video_dimensions` / `missing_audio_codec` | 探测有返回值，但缺少时长、有效视频尺寸或可识别的音轨编码。 |
| `mode=probe_failed` | 即便 Jellyfin 返回旧轨道，本次也不会记为成功刷新。 |
| `mode=cooldown`、`retry_after_seconds` | 本次跳过探测，剩余时间向上取整到秒。 |

网关连接 Jellyfin 使用 `http://jellyfin:8096`，Jellyfin 读取 STRM 回访网关使用 `http://direct:9096`。两边都应能在各自容器内访问对方。重建容器时请保留共享网络及服务别名，见[双向连通检查](../../docs/PLAYBACK.md#jellyfin-地址与后台探测)。

## 实测记录

2026-10-17，《交锋》第 23 集，同一 PlaybackInfo 接口：

| 场景 | 网关内完整请求 | 说明 |
| --- | ---: | --- |
| 修复前用户播放 | 16,144.153 ms | `dm764s1wqi1o-3`，等待后端响应头 16,130.856 ms |
| 修复后，Jellyfin 刚启动 | 549.497 ms | `dm76ukfcrisx-o`，复用已有信息 |
| 随后两次请求 | 54.042 / 32.406 ms | `dm76ukp42zhx-p` / `dm76ukqeyhm4-q` |
| 人为过期后重新探测 | 5,292.041 ms | `dm76w1h621nn-s`，其中小采样探测 2,012.486 ms |
| 重新探测后两次复用 | 33.007 / 21.220 ms | `dm76w3x3bgd4-w` / `dm76w3y13a1q-x` |
| 最终版强制刷新、4 请求并发 | 1,392.329–1,426.823 ms | 只执行一次探测，探测 1,270.570 ms；4 个独立播放会话 |
| 最终版随后复用 | 21.837 ms | `dm76yy5822c0-1l` |
| 用户再次实际播放，22:57 | 26.472 ms | `dm779hwqlizk-1m`，复用媒体信息 4.913 ms |

这是不同请求的逐条实测，不是日志行之间的时间间隔，也不是播放器出首帧的时间。复用请求保持 5 条原有轨道和 2763.050667 秒时长；另外验证了真实用户令牌、独立播放会话、未登录 401，以及视频 Range 返回 206。

最终并发验收同时从进程列表捕获到实际 ffprobe 参数 `-analyzeduration 5000000 -probesize 5000000`。强制刷新标记成功清除，插件状态为 `Active`，Jellyfin 健康检查为 `Healthy`。

22:57 用户播放的首次视频取链请求 `dm779j1qvlrw-1o` 在网关内耗时 284.332 ms，其中请求 115 为 242.514 ms；之后两次命中缓存的取链请求为 42.500 / 39.280 ms。本次没有重新探测、鉴权失败或取链重试。服务端日志不覆盖 302 之后的 CDN 连接、媒体读取、缓冲和首帧时间，剩余体感等待需结合客户端记录继续定位。
