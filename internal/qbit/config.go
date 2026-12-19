package qbit

import (
	"fmt"
	"net/url"
	"strings"
)

const SettingKey = "qbittorrent"

type Config struct {
	Enabled              bool   `json:"enabled"`
	URL                  string `json:"url"`
	Username             string `json:"username"`
	Password             string `json:"password,omitempty"`
	HasPassword          bool   `json:"has_password,omitempty"`
	Tag                  string `json:"tag"`
	Category             string `json:"category"`
	RemoteDownloadDir    string `json:"remote_download_dir"`
	LocalDownloadDir     string `json:"local_download_dir"`
	AutoUpload           bool   `json:"auto_upload"`
	CleanupAfterHours    int    `json:"cleanup_after_hours"`    // Default 72 (3 days); 0 disables auto cleanup
	FallbackFrom115      bool   `json:"fallback_from_115"`      // Auto-handover stalled 0% 115 offline PT tasks to qB
	FallbackAfterMinutes int    `json:"fallback_after_minutes"` // Default 3 minutes
}

func DefaultConfig() Config {
	return Config{
		Enabled:              false,
		Username:             "admin",
		Tag:                  "115-direct",
		Category:             "115-direct",
		RemoteDownloadDir:    "/downloads",
		LocalDownloadDir:     "/mnt/qb-downloads",
		AutoUpload:           true,
		CleanupAfterHours:    72,
		FallbackFrom115:      true,
		FallbackAfterMinutes: 3,
	}
}

func (c Config) Normalized() Config {
	out := c
	out.URL = strings.TrimRight(strings.TrimSpace(out.URL), "/")
	out.Username = strings.TrimSpace(out.Username)
	if out.Username == "" {
		out.Username = "admin"
	}
	out.Tag = strings.TrimSpace(out.Tag)
	if out.Tag == "" {
		out.Tag = "115-direct"
	}
	out.Category = strings.TrimSpace(out.Category)
	if out.Category == "" {
		out.Category = out.Tag
	}
	out.RemoteDownloadDir = strings.TrimRight(strings.TrimSpace(out.RemoteDownloadDir), "/")
	if out.RemoteDownloadDir == "" {
		out.RemoteDownloadDir = "/downloads"
	}
	out.LocalDownloadDir = strings.TrimRight(strings.TrimSpace(out.LocalDownloadDir), "/")
	if out.LocalDownloadDir == "" {
		out.LocalDownloadDir = "/mnt/qb-downloads"
	}
	if out.CleanupAfterHours < 0 {
		out.CleanupAfterHours = 0
	}
	if out.CleanupAfterHours > 24*365 {
		out.CleanupAfterHours = 24 * 365
	}
	if out.FallbackAfterMinutes < 1 {
		out.FallbackAfterMinutes = 3
	}
	if out.FallbackAfterMinutes > 120 {
		out.FallbackAfterMinutes = 120
	}
	return out
}

func (c Config) Masked() Config {
	out := c.Normalized()
	out.HasPassword = strings.TrimSpace(out.Password) != ""
	out.Password = ""
	return out
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.URL) == "" {
		if c.Enabled {
			return fmt.Errorf("请填写 qBittorrent WebUI 地址")
		}
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(c.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("qBittorrent WebUI 地址无效，需以 http:// 或 https:// 开头")
	}
	if strings.ContainsAny(c.Tag, ",;\r\n") {
		return fmt.Errorf("qB 标签不能包含逗号或换行")
	}
	return nil
}
