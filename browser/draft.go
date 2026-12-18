package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
)

// 草稿存在浏览器本地。普通 Browser.Close 会删除整个用户目录，
// 因此专用实例须在启动后解除 launcher 对目录的清理。
func WithDraftPage(ctx context.Context, headless bool, fn func(*rod.Page) error, options ...Option) (result error) {
	cfg := &browserConfig{}
	for _, opt := range options {
		opt(cfg)
	}
	data, err := cookies.NewLoadCookie(cookies.GetCookiesFilePath()).LoadCookies()
	if err != nil {
		return fmt.Errorf("读取登录会话: %w", err)
	}
	var session []*proto.NetworkCookie
	if json.Unmarshal(data, &session) != nil || len(session) == 0 {
		return errors.New("草稿需要有效登录会话")
	}
	for _, c := range session {
		if c == nil {
			return errors.New("登录会话损坏")
		}
	}
	root := os.Getenv("XHS_DRAFT_DIR")
	if root == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		root = filepath.Join(base, "xiaohongshu-mcp")
	}
	if !filepath.IsAbs(root) {
		return errors.New("XHS_DRAFT_DIR 必须是绝对路径")
	}
	profile := filepath.Join(root, "draft-profile")
	if err := os.MkdirAll(profile, 0700); err != nil {
		return err
	}
	bin, err := EnsureBrowser()
	if err != nil {
		return err
	}
	start, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	l := launcher.New().Context(start).Bin(bin).UserDataDir(profile).Headless(headless).
		RemoteDebuggingPort(0).Set("lang", "zh-CN")
	if cfg.proxy != "" {
		l.Proxy(cfg.proxy)
	}
	if cfg.fingerprintSeed > 0 {
		l.Set("fingerprint", strconv.Itoa(cfg.fingerprintSeed)).Set("fingerprint-brand", "Chrome")
	}
	url, err := l.Launch()
	if err != nil {
		return fmt.Errorf("草稿浏览器启动失败，请确认专用窗口未被占用: %w", err)
	}
	b := rod.New().ControlURL(url)
	if err := b.Connect(); err != nil {
		l.Kill()
		return err
	}
	defer func() {
		closing := b.Timeout(5 * time.Second)
		defer closing.CancelTimeout()
		_ = closing.Close()
		done := make(chan struct{})
		go func() {
			// Cleanup 同时等待进程退出和删除用户目录。先移除清理目标，
			// 只等待浏览器完成写盘并释放锁，供下一次调用复用。
			l.UserDataDir("").Cleanup()
			close(done)
		}()
		select {
		case <-done:
		case <-closing.GetContext().Done():
			l.Kill()
			if result == nil {
				result = errors.New("浏览器未正常退出，草稿持久化状态未知，请核对后再操作")
			}
		}
	}()
	// 必须使用当前会话，不能在切换账号或删除 cookies 后沿用旧登录。
	if err := b.SetCookies(nil); err != nil {
		return err
	}
	if err := b.SetCookies(proto.CookiesToParams(session)); err != nil {
		return err
	}
	page, err := b.Context(ctx).Page(proto.TargetCreateTarget{})
	if err != nil {
		return err
	}
	return fn(page)
}
