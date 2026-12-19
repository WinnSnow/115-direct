package main

import (
	"fmt"
	"strings"
	"time"
)

func panLoginAlert(err error) (title, body string) {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not configured"):
		return "请登录 115", "账号未配置，播放和同步可能受影响。\n请到「系统设置 → 115 账号、OAuth 与防风控」扫码登录。"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"), strings.Contains(msg, "超时"):
		return "115 登录检查超时", "请检查网络连接，稍后再试。"
	case strings.Contains(msg, "not login"), strings.Contains(msg, "登录失效"), strings.Contains(msg, "凭证失效"):
		return "115 登录已失效", "播放和同步可能受影响。\n请到「系统设置 → 115 账号、OAuth 与防风控」重新扫码登录。"
	default:
		// The driver can report a bad cookie on transport failures too.
		return "115 登录检查异常", "播放和同步可能受影响。\n请检查网络和 115 登录状态，确认失效后重新扫码。"
	}
}

func panRiskAlert(reason string, until time.Time) (string, string) {
	msg := "请求过于频繁，已暂停部分操作。"
	title := "115 已限流"
	if strings.Contains(reason, "验证码") || strings.Contains(strings.ToLower(reason), "verify") {
		title = "115 需要验证"
		msg = "已暂停部分操作，请在 115 应用中完成验证。"
	}
	return title, fmt.Sprintf("%s\n预计 %s 解除暂停，无需手动重试。", msg, until.Local().Format("15:04"))
}
