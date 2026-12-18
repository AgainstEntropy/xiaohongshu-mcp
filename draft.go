package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

func registerDraftTool(server *mcp.Server, app *AppServer) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "save_draft",
		Description: "新建图文或视频草稿。上传素材到创作中心，仅暂存到 MCP 专用浏览器，不发布。与日常浏览器和手机草稿箱独立。结果不明时勿重试。",
		Annotations: &mcp.ToolAnnotations{Title: "Save Draft", DestructiveHint: boolPtr(false)},
	}, withPanicRecovery("save_draft", func(ctx context.Context, _ *mcp.CallToolRequest, args xiaohongshu.Draft) (*mcp.CallToolResult, any, error) {
		id, err := app.xiaohongshuService.SaveDraft(ctx, args)
		if err != nil {
			return nil, nil, err
		}
		text := fmt.Sprintf("草稿箱已核对新增条目《%s》（ID %s）。未发布。使用同一配置运行 -open-drafts 查看，发布前请复核内容和声明。", args.Title, id)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	}))
}

// 同一进程的草稿请求共享一个专用浏览器目录。
var draftLock sync.Mutex

func (s *XiaohongshuService) SaveDraft(ctx context.Context, d xiaohongshu.Draft) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	if !draftLock.TryLock() {
		return "", errors.New("草稿箱正在使用中")
	}
	defer draftLock.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var id string
	err := withDraftPage(ctx, configs.IsHeadless(), func(page *rod.Page) error {
		var err error
		id, err = d.Save(page)
		return err
	})
	return id, err
}

func withDraftPage(ctx context.Context, headless bool, fn func(*rod.Page) error) error {
	return browser.WithDraftPage(ctx, headless, fn, browser.WithFingerprintSeed(configs.FingerprintSeed()), browser.WithProxy(configs.Proxy()))
}

func showDraftBox() error {
	return withDraftPage(context.Background(), false, func(page *rod.Page) error {
		if err := xiaohongshu.OpenDraftBox(page); err != nil {
			return err
		}
		// 关闭最后一个标签或直接退出浏览器均结束查看模式。
		for range page.Browser().Context(page.GetContext()).Event() {
		}
		return nil
	})
}
