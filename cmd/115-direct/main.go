package main

import (
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/local/115-direct/internal/backup"
	"github.com/local/115-direct/internal/config"
	"github.com/local/115-direct/internal/httpapi"
	"github.com/local/115-direct/internal/jellyfin"
	"github.com/local/115-direct/internal/netproxy"
	"github.com/local/115-direct/internal/notice"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/qbit"
	"github.com/local/115-direct/internal/rsssub"
	"github.com/local/115-direct/internal/scheduler"
	"github.com/local/115-direct/internal/secure"
	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/subtitles"
	"github.com/local/115-direct/internal/syncer"
	"github.com/local/115-direct/internal/tmdb"
	"github.com/local/115-direct/internal/tvbox"
	"github.com/local/115-direct/internal/uploader"
	"github.com/local/115-direct/internal/wecom"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--healthcheck" {
		addr := config.Load().ListenAddr
		host, port, err := net.SplitHostPort(addr)
		if err != nil || port == "" {
			port = "9527"
		}
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
		if err != nil || resp.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		return
	}
	_ = syscall.Umask(0o077)
	cfg := config.Load()
	if strings.TrimSpace(cfg.AdminPassword) == "" {
		panic("ADMIN_PASSWORD must be set in .env or the service environment")
	}
	if err := cfg.Prepare(); err != nil {
		panic(err)
	}
	vault, err := secure.LoadOrCreate(cfg.MasterKeyPath())
	if err != nil {
		panic(err)
	}
	secret, err := os.ReadFile(cfg.MasterKeyPath())
	if err != nil {
		panic(err)
	}
	st, err := store.Open(cfg.DatabasePath(), vault)
	if err != nil {
		panic(err)
	}
	defer st.Close()
	configureLogging(st, cfg.LogLevel)
	pan := pan115.New()
	pan.ConfigureHTTP(&http.Client{Transport: netproxy.New(st, "pan"), Timeout: 30 * time.Second})
	var panCfg struct {
		Cookie string `json:"cookie"`
	}
	if st.GetSetting(context.Background(), "pan", &panCfg) == nil && panCfg.Cookie != "" {
		if err := pan.SetCookie(panCfg.Cookie); err != nil {
			slog.Warn("stored cookie rejected", "error", err)
		}
	}

	tmdbClient := tmdb.New(func(ctx context.Context) (string, error) {
		var value struct {
			Token string `json:"token"`
		}
		err := st.GetSetting(ctx, "tmdb", &value)
		return value.Token, err
	})
	jellyLoader := func(ctx context.Context) (jellyfin.Config, error) {
		var value jellyfin.Config
		err := st.GetSetting(ctx, "jellyfin", &value)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		if err == nil {
			err = value.Resolve()
		}
		return value, err
	}
	jellyClient := jellyfin.NewClient(jellyLoader)
	tmdbClient.HTTP.Transport = netproxy.New(st, "tmdb")
	tmdbClient.Cache = st
	tmdbClient.ImageHTTP = &http.Client{Transport: netproxy.New(st, "images"), Timeout: 30 * time.Second}
	jellyClient.HTTP.Transport = netproxy.New(st, "jellyfin")
	jobs := organize.NewService(st, pan, tmdbClient, secret, organize.DirectoryConfig{STRMPath: cfg.STRMPath(), PendingPath: cfg.PendingDir, GatewayURL: cfg.PublicURL})
	jobs.Refresh = jellyClient.Refresh
	jobs.RefreshRescraped = jellyClient.RefreshRescraped
	jobs.Watched = jellyClient.WatchedByTMDB
	wecomLoader := func(ctx context.Context) (wecom.Config, error) {
		var value wecom.Config
		err := st.GetSetting(ctx, "wecom", &value)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return value, err
	}
	wecomHandler := wecom.NewHandler(st, jobs, wecomLoader)
	wecomHandler.Pan = pan
	wecomHandler.HTTP.Transport = netproxy.New(st, "wecom")
	rateCfg := pan115.DefaultRateLimitConfig()
	if st.GetSetting(context.Background(), "pan_ratelimit", &rateCfg) == nil {
		pan.SetRateLimit(rateCfg)
	}
	pan.OnRiskControl = func(reason string, until time.Time) {
		slog.Warn("115 risk control cooldown triggered", "reason", reason, "until", until)
		st.Log(context.Background(), "runtime", "warning", fmt.Sprintf("触发 115 防风控保护，进入冷静期至 %s：%s", until.Local().Format("15:04:05"), reason))
		title, body := panRiskAlert(reason, until)
		wecomHandler.NotifyAlert(context.Background(), "pan_auth", "pan:risk_control", title, body)
	}
	jobs.Notify = func(ctx context.Context, user string, message notice.Message) {
		if err := wecomHandler.SendNotice(ctx, user, message); err != nil {
			slog.Warn("WeCom notify failed", "error", err)
		}
	}
	jobs.Alert = wecomHandler.Alert
	rssService := rsssub.NewService(st, pan, jobs, &http.Client{Transport: netproxy.New(st, "tmdb"), Timeout: 15 * time.Second})
	rssService.CMSJellyfinHTTP = &http.Client{Transport: netproxy.New(st, "jellyfin"), Timeout: 15 * time.Second}
	rssService.TMDB = tmdbClient
	rssService.Alert = wecomHandler.Alert
	rssService.Watched = jellyClient.WatchedByTMDB
	cmsConfig := jellyfin.DefaultCMSConfig()
	if err := st.GetSetting(context.Background(), "cms", &cmsConfig); err != nil && !errors.Is(err, sql.ErrNoRows) {
		panic(err)
	}
	runCtx, runCancel := context.WithCancel(context.Background())
	defer runCancel()
	migrationReadOnly := cmsConfig.MigrationReadOnly
	cmsWorkerDone := make(chan struct{})
	subtitleManager := subtitles.New(jobs, netproxy.New(st, "pan"), jellyClient.RefreshSubtitles)
	if !migrationReadOnly {
		subtitleManager.Start(runCtx)
		jobs.OnPublished = subtitleManager.Queue
		jobs.OnOrganized = rssService.QueueCMSSync
		go func() {
			defer close(cmsWorkerDone)
			rssService.RunCMSSync(runCtx)
		}()
		jobs.Start(runCtx)
	}
	syncService := syncer.New(st, pan, secret, organize.DirectoryConfig{STRMPath: cfg.STRMPath(), PendingPath: cfg.PendingDir, GatewayURL: cfg.PublicURL})
	syncService.Refresh = jellyClient.Refresh
	syncService.LibraryMu = jobs.LibraryMutex()
	syncService.OnSidecars = subtitleManager.Queue
	syncService.ExternalSchedule = true
	syncService.OnChanged = func(ctx context.Context) error {
		if err := jobs.QueuePendingLocal(ctx); err != nil {
			return err
		}
		_, err := jobs.SubmitScrape(ctx)
		return err
	}
	wecomHandler.Sync = syncService
	if !migrationReadOnly {
		syncService.Start(runCtx)
	}
	var uploadCfg uploader.Config
	if err := st.GetSetting(context.Background(), "upload", &uploadCfg); err != nil {
		uploadCfg = uploader.Config{LocalDir: cfg.UploadDir, Channel: "auto", ScanInterval: 30, StableSeconds: 30}
	} else if uploadCfg.LocalDir == "" {
		uploadCfg.LocalDir = cfg.UploadDir
	}
	uploadService := uploader.New(st, pan, uploadCfg)
	uploadService.OpenHTTP = &http.Client{Transport: netproxy.New(st, "pan"), Timeout: 30 * time.Second}
	uploadService.OnUploaded = jobs.IngestUploaded
	qbService := qbit.NewService(st, uploadService, jobs)
	qbService.Alert = wecomHandler.Alert
	rssService.QB = qbService
	uploadService.OnFailure = func(ctx context.Context, task store.UploadTask) {
		if qbService.IsManagedUpload(ctx, task.ID) {
			return
		}
		title := "上传 115 失败"
		if strings.Contains(task.Error, "上传已完成但本地映射失败") {
			title = "上传后登记失败"
		}
		wecomHandler.NotifyAlert(ctx, "download_fail", "upload:"+task.ID, title,
			organize.ReleaseLabel(task.Filename)+"\n请到「入库与追更 → 本地上传」查看任务并重试。")
	}
	if !migrationReadOnly {
		uploadService.Start(runCtx)
	}

	auth, err := httpapi.NewAuth(cfg.AdminUser, cfg.AdminPassword, secret, cfg.SessionTTL, strings.HasPrefix(cfg.PublicURL, "https://"))
	if err != nil {
		panic(err)
	}
	var authCfg struct {
		PasswordHash string `json:"password_hash"`
	}
	if err := st.GetSetting(context.Background(), "auth", &authCfg); err == nil && authCfg.PasswordHash != "" {
		if err := auth.LoadPasswordHash(authCfg.PasswordHash); err != nil {
			panic(err)
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		panic(err)
	}
	userCount, err := st.CountUsers(context.Background())
	if err != nil {
		panic(err)
	}
	if userCount == 0 {
		if err := st.EnsureUser(context.Background(), cfg.AdminUser, auth.PasswordHash(), "admin"); err != nil {
			panic(err)
		}
	}
	auth.SetUserLookup(func(username string) (httpapi.AuthUser, error) {
		user, err := st.GetUser(context.Background(), username)
		if err != nil {
			return httpapi.AuthUser{}, err
		}
		return httpapi.AuthUser{Username: user.Username, PasswordHash: user.PasswordHash, Role: user.Role, Enabled: user.Enabled}, nil
	})
	gateway := jellyfin.NewGateway(st, pan, secret, jellyLoader)
	gateway.BackendTransport = netproxy.New(st, "jellyfin")
	gateway.BackendHTTP = &http.Client{Transport: gateway.BackendTransport, Timeout: 15 * time.Second}
	gateway.OnAlert = wecomHandler.NotifyAlert
	cmsRuntime := &jellyfin.CMSRuntime{Store: st}
	gateway.CMSLoader = cmsRuntime.Bridge

	wecomHandler.StatusSnapshot = func(ctx context.Context) string {
		panState := "115 正常"
		if err := pan.Check(ctx); err != nil {
			panState, _ = panLoginAlert(err)
		}
		redirects := 0
		for _, ev := range gateway.PlaybackEvents("") {
			if ev.Mode == "cdn_redirect" {
				redirects++
			}
		}
		return wecomHandler.SystemStatus(ctx, panState, redirects)
	}

	syncCfg := syncer.Config{Enabled: true, IntervalMinutes: 5}
	_ = st.GetSetting(context.Background(), "sync", &syncCfg)
	if syncCfg.IntervalMinutes < 1 {
		syncCfg.IntervalMinutes = 5
	}
	sched := scheduler.New(st)
	sched.Register(scheduler.JobSpec{
		ID:              "incremental_sync",
		Name:            "115 媒体库增量同步",
		Description:     "定时增量扫描 115 分类目录变动并自动生成/更新本地 STRM 与待整理队列。",
		Category:        "sync",
		DefaultEnabled:  syncCfg.Enabled,
		DefaultInterval: syncCfg.IntervalMinutes,
		MinInterval:     1,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			if err := syncService.RunIncremental(ctx); err != nil {
				return "", err
			}
			stInfo := syncService.Status()
			return fmt.Sprintf("扫描 %d 文件 · 新增 %d · 失效 %d", stInfo.Files, stInfo.Created, stInfo.Unavailable), nil
		},
		OnConfigChange: func(ctx context.Context, enabled bool, intervalMinutes int) error {
			return st.PutSetting(ctx, "sync", syncer.Config{Enabled: enabled, IntervalMinutes: intervalMinutes})
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "full_sync",
		Name:            "115 媒体库每日全量对账",
		Description:     "每日全量核对 115 分类目录与本地 STRM 索引，修复缺失与失联条目。",
		Category:        "sync",
		DefaultEnabled:  true,
		DefaultInterval: 1440,
		MinInterval:     60,
		MaxInterval:     10080,
		Run: func(ctx context.Context) (string, error) {
			if err := syncService.RunFull(ctx); err != nil {
				return "", err
			}
			stInfo := syncService.Status()
			return fmt.Sprintf("全量核对 %d 文件 · 新增 %d · 失效 %d", stInfo.Files, stInfo.Created, stInfo.Unavailable), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "share_subscriptions",
		Name:            "115 分享追更订阅巡检",
		Description:     "按各订阅间隔检查启用中的 115 分享链接，发现新集自动增量转存、刮削并推企微。",
		Category:        "subscription",
		DefaultEnabled:  true,
		DefaultInterval: 30,
		MinInterval:     15,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			sum, err := jobs.CheckDueSubscriptions(ctx, false)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已查 %d 项 · 发现更新 %d · 跳过未到期 %d · 失败 %d", sum.Checked, sum.Updated, sum.Skipped, sum.Failed), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "rss_subscriptions",
		Name:            "RSS 磁力追更订阅巡检",
		Description:     "轻量唤醒检查：绑定 TMDB 的订阅按分集播出日智能排期（未到播出日不搜索，播出窗口内按订阅周期搜，缺集低频补齐，完结自动停止）；未绑定 TMDB 的订阅按固定周期巡检。",
		Category:        "subscription",
		DefaultEnabled:  true,
		DefaultInterval: 30,
		MinInterval:     10,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			sum, err := rssService.CheckDueSubscriptions(ctx, false)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已查 %d 项 · 命中 %d 项 · 提交离线 %d 条 · 跳过 %d · 失败 %d", sum.Checked, sum.Updated, sum.Submitted, sum.Skipped, sum.Failed), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "rss_offline_watcher",
		Name:            "RSS 离线完成自动整理",
		Description:     "巡检 RSS 追更提交的 115 离线任务，下载完成后自动入队刮削整理、生成 STRM 并刷新 Jellyfin。",
		Category:        "subscription",
		DefaultEnabled:  true,
		DefaultInterval: 3,
		MinInterval:     1,
		MaxInterval:     60,
		Run: func(ctx context.Context) (string, error) {
			sum, err := rssService.SyncOfflineTasks(ctx)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("检查 %d 条 · 触发整理 %d · 已整理 %d · 失败 %d", sum.Checked, sum.QueuedJobs, sum.Organized, sum.Failed), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "qb_sync",
		Name:            "qBittorrent 协作同步与到期清理",
		Description:     "同步带 115-direct 标签的 qB 任务进度，下载完成后自动从 SMB 挂载目录秒传/上传至 115 并整理入库，保种满设定小时数（默认 72 小时/3 天）后自动删除种子与本地目录文件。",
		Category:        "subscription",
		DefaultEnabled:  true,
		DefaultInterval: 1,
		MinInterval:     1,
		MaxInterval:     60,
		Run: func(ctx context.Context) (string, error) {
			sum, err := qbService.Sync(ctx)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("检查 %d · 纳管 %d · 入列上传 %d · 已传115 %d · 到期清理 %d · 失败 %d", sum.Checked, sum.Adopted, sum.Enqueued, sum.Uploaded, sum.Cleaned, sum.Failed), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "pan_health_check",
		Name:            "115 凭证健康巡检",
		Description:     "定期验证 115 登录凭证有效性，一旦掉线或失效立即推送企业微信告警。",
		Category:        "health",
		DefaultEnabled:  true,
		DefaultInterval: 30,
		MinInterval:     5,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			if err := pan.Check(ctx); err != nil {
				title, body := panLoginAlert(err)
				wecomHandler.NotifyAlert(ctx, "pan_auth", "pan:auth_expired", title, body)
				return "", err
			}
			return "115 登录凭证有效，接口鉴权正常", nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:                  "tmdb_recent_metadata",
		Name:                "TMDB 元数据定时补全",
		Description:         "按单集播出日期补齐简介、缩略图和剧集、季海报，更新评分与时长。保留手动修改，仅通知 Jellyfin 刷新有变化的条目。",
		Category:            "organize",
		DefaultEnabled:      true,
		DefaultInterval:     360,
		MinInterval:         60,
		MaxInterval:         10080,
		DefaultLookbackDays: 30,
		RunWithLookback:     jobs.RefreshRecentMetadata,
	})
	sched.Register(scheduler.JobSpec{
		ID:              "received_organize",
		Name:            "115 接收目录增量整理",
		Description:     "扫描 115 接收目录中尚未归类的资源并自动提交刮削整理队列。",
		Category:        "organize",
		DefaultEnabled:  false,
		DefaultInterval: 60,
		MinInterval:     10,
		MaxInterval:     1440,
		Run: func(ctx context.Context) (string, error) {
			res, err := jobs.QueueReceived(ctx)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("入队 %d · 重试 %d · 跳过 %d · 待确认 %d", res.Queued, res.Requeued, res.Skipped, res.NeedsConfirmation), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "received_cleanup",
		Name:            "接收目录过期原件清理",
		Description:     "按整理策略配置的保留天数清理已完成转存的过期接收原件（策略开启时生效）。",
		Category:        "organize",
		DefaultEnabled:  true,
		DefaultInterval: 360,
		MinInterval:     30,
		MaxInterval:     10080,
		Run: func(ctx context.Context) (string, error) {
			res, err := jobs.CleanupReceived(ctx)
			if err != nil {
				return "", err
			}
			if !res.Enabled {
				return "策略未启用过期自动清理，已跳过", nil
			}
			return fmt.Sprintf("保留 %d 天 · 已清理 %d · 跳过 %d", res.Days, res.Removed, res.Skipped), nil
		},
	})
	backupMgr := backup.New(st, cfg.DataDir)
	sched.Register(scheduler.JobSpec{
		ID:              "library_reconcile",
		Name:            "媒体库台账一致性核对",
		Description:     "核对成品库 STRM 目录结构与数据库台账一致性，自动补齐与纠正偏差。",
		Category:        "organize",
		DefaultEnabled:  false,
		DefaultInterval: 1440,
		MinInterval:     60,
		MaxInterval:     10080,
		Run: func(ctx context.Context) (string, error) {
			res, err := jobs.ReconcileLibrary(ctx)
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("新建目录 %d · 修正 %d · 跳过 %d", res.Created, res.Moved, res.Skipped), nil
		},
	})
	sched.Register(scheduler.JobSpec{
		ID:              "daily_backup",
		Name:            "数据库与密钥每日定时快照",
		Description:     "通过 SQLite 热备生成包含台账与主密钥的一致性 .tar.gz 快照（自动保留最近 7 份）。",
		Category:        "health",
		DefaultEnabled:  true,
		DefaultInterval: 1440,
		MinInterval:     60,
		MaxInterval:     10080,
		Run: func(ctx context.Context) (string, error) {
			snap, err := backupMgr.CreateSnapshot(ctx, "scheduled")
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("已创建快照 %s（%.1f KB）", snap.Name, float64(snap.Size)/1024), nil
		},
	})
	if !migrationReadOnly {
		sched.Start(runCtx)
	}

	api := &httpapi.Server{CMS: cmsRuntime, CMSListen: cfg.CMSLegacyAddr, GatewayListen: cfg.GatewayAddr, MigrationReadOnly: migrationReadOnly, Store: st, Pan: pan, Jobs: jobs, TMDB: tmdbClient, Jellyfin: jellyClient, Gateway: gateway, WeCom: wecomHandler, Auth: auth, Sync: syncService, Upload: uploadService, RSS: rssService, QB: qbService, Scheduler: sched, Backup: backupMgr, STRMRoot: cfg.STRMPath(), DataDir: cfg.DataDir}
	api.Subtitles = subtitleManager
	sources, sourceErr := tvbox.New(st, cfg.PublicURL)
	if sourceErr != nil {
		slog.Error("影视源配置读取失败，已关闭订阅分发")
	} else {
		api.TVBox = sources
		if !migrationReadOnly {
			go sources.Run(runCtx)
		}
	}
	if !migrationReadOnly {
		if err := api.RecoverUploadSessions(context.Background()); err != nil {
			slog.Error("upload session recovery", "error", err)
		}
	}
	adminServer := &http.Server{Addr: cfg.ListenAddr, Handler: api.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	gatewayServer := &http.Server{Addr: cfg.GatewayAddr, Handler: sources.Gateway(gateway), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	legacyServer := &http.Server{Addr: cfg.CMSLegacyAddr, Handler: cmsRuntime, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	go serve("cms-legacy", legacyServer)
	go serve("admin", adminServer)
	go serve("gateway", gatewayServer)
	slog.Info("115 Direct started", "admin", cfg.ListenAddr, "gateway", cfg.GatewayAddr)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = adminServer.Shutdown(ctx)
	_ = gatewayServer.Shutdown(ctx)
	_ = legacyServer.Shutdown(ctx)
	runCancel()
	if !migrationReadOnly {
		select {
		case <-cmsWorkerDone:
		case <-ctx.Done():
		}
	}
	// Give background workers holding LibraryMu/SQLite a brief chance to wind down cleanly.
	jobs.LibraryMutex().Lock()
	jobs.LibraryMutex().Unlock()
}

func configureLogging(st *store.Store, levels ...string) {
	level := slog.LevelInfo
	if len(levels) > 0 {
		switch strings.ToLower(strings.TrimSpace(levels[0])) {
		case "debug":
			level = slog.LevelDebug
		case "warn", "warning":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		}
	}
	// SetDefault redirects log.Print to slog, so the sink must not use the default log handler.
	slog.SetDefault(slog.New(&store.LogHandler{Store: st, Next: slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})}))
}

func serve(name string, server *http.Server) {
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error(name+" server stopped", "error", err)
		os.Exit(1)
	}
}
