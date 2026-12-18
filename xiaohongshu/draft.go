package xiaohongshu

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/h2non/filetype"
	"github.com/xpzouying/xiaohongshu-mcp/pkg/xhsutil"
)

// Draft 是独立的 MCP 输入，不接受可见范围、定时或发布参数。
type Draft struct {
	Title         string   `json:"title" jsonschema:"非空标题，最多20个汉字，同类型已有同名草稿时停止"`
	Content       string   `json:"content" jsonschema:"非空正文，不含话题标签"`
	Images        []string `json:"images,omitempty" jsonschema:"按顺序排列的本地图片绝对路径，与 video 二选一"`
	Video         string   `json:"video,omitempty" jsonschema:"单个本地视频绝对路径，与 images 二选一"`
	Tags          []string `json:"tags,omitempty" jsonschema:"最多10个话题，不需要井号"`
	IsOriginal    bool     `json:"is_original,omitempty" jsonschema:"用户明确授权时才勾选原创声明"`
	IsAIGenerated bool     `json:"is_ai_generated,omitempty" jsonschema:"勾选笔记含AI合成内容"`
}

func (d Draft) Validate() error {
	if strings.TrimSpace(d.Title) == "" || d.Title != strings.TrimSpace(d.Title) || strings.ContainsAny(d.Title, "\r\n") || xhsutil.CalcTitleLength(d.Title) > 20 {
		return errors.New("请输入有效单行标题，去除首尾空白且不超过20个汉字")
	}
	if strings.TrimSpace(d.Content) == "" {
		return errors.New("正文不能为空")
	}
	if len(d.Tags) > 10 {
		return errors.New("话题超过10个")
	}
	for _, tag := range d.Tags {
		if strings.TrimSpace(strings.TrimLeft(tag, "#")) == "" {
			return errors.New("话题不能为空")
		}
	}
	if (len(d.Images) > 0) == (d.Video != "") {
		return errors.New("images 与 video 必须二选一")
	}
	paths, kind := d.Images, "image"
	if d.Video != "" {
		paths, kind = []string{d.Video}, "video"
	}
	for i, path := range paths {
		if !filepath.IsAbs(path) {
			return errors.New("请提供本地媒体绝对路径")
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("第%d个文件不存在或不是普通文件", i+1)
		}
		media, err := filetype.MatchFile(path)
		if err != nil || media.MIME.Type != kind {
			return fmt.Errorf("第%d个文件不是可识别的 %s", i+1, kind)
		}
	}
	return nil
}

func OpenDraftBox(page *rod.Page) error {
	p := page.Timeout(creatorReadyTimeout)
	defer p.CancelTimeout()
	if err := p.Navigate(urlOfPublic); err != nil {
		return err
	}
	if err := waitCreatorPublishPage(p); err != nil {
		return err
	}
	box, err := p.Element(".draft-title-box")
	if err != nil {
		return fmt.Errorf("未找到草稿箱: %w", err)
	}
	if err := box.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return err
	}
	drawer, err := p.Element(".draft-drawer .draft-tabs")
	if err != nil {
		return err
	}
	return drawer.WaitVisible()
}

type draftList map[string]string // draft id -> title

var draftTab = regexp.MustCompile(`^(图文|视频)笔记\s*[(（](\d+)[)）]$`)

func readDrafts(page *rod.Page, kind string) (draftList, error) {
	if err := OpenDraftBox(page); err != nil {
		return nil, err
	}
	p := page.Timeout(10 * time.Second)
	defer p.CancelTimeout()
	label := "图文"
	if kind == "video" {
		label = "视频"
	}
	tab, err := p.ElementR(".draft-drawer .draft-tabs .tab-item", "^"+label+"笔记")
	if err != nil {
		return nil, err
	}
	if err := tab.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return nil, err
	}
	// 列表从本地数据库异步载入，切换标签时可能仍是上一类的数据。
	if _, err := p.ElementR(".draft-drawer .draft-tabs .tab-item.active", "^"+label+"笔记"); err != nil {
		return nil, err
	}
	if err := p.WaitDOMStable(600*time.Millisecond, 0); err != nil {
		return nil, err
	}
	tip, err := p.Element(".draft-drawer .draft-tip")
	if err != nil {
		return nil, err
	}
	text, err := tip.Text()
	if err != nil {
		return nil, err
	}
	if strings.Contains(text, "无法保存草稿") {
		return nil, errors.New("浏览器草稿空间不足")
	}
	name, err := tab.Text()
	if err != nil {
		return nil, err
	}
	match := draftTab.FindStringSubmatch(strings.TrimSpace(name))
	if match == nil || match[1] != label {
		return nil, errors.New("无法确认草稿箱数量")
	}
	count, err := strconv.Atoi(match[2])
	if err != nil {
		return nil, err
	}
	items, err := p.Elements(".draft-drawer .draft-list .draft-item")
	if err != nil {
		return nil, err
	}
	list := draftList{}
	for _, item := range items {
		id, err := item.Attribute("data-draft-id")
		if err != nil || id == nil || *id == "" {
			return nil, errors.New("草稿缺少 ID")
		}
		media, err := item.Attribute("data-draft-type")
		if err != nil || media == nil || *media != kind {
			return nil, errors.New("草稿类型不符")
		}
		title, err := item.Element(".draft-title-text")
		if err != nil {
			return nil, err
		}
		value, err := title.Property("textContent")
		if err != nil {
			return nil, err
		}
		list[*id] = strings.TrimSpace(value.Str())
	}
	if len(list) != count || len(items) != count {
		return nil, errors.New("草稿数量和条目不一致")
	}
	return list, nil
}

func (before draftList) checkNew(title string) error {
	if len(before) >= 100 {
		return errors.New("此类草稿已满，停止以免覆盖旧稿")
	}
	for _, existing := range before {
		if existing == title {
			return errors.New("已有同名草稿，请用 -open-drafts 核对，未新建")
		}
	}
	return nil
}

func (before draftList) verify(after draftList, title string) (string, error) {
	if len(after) != len(before)+1 {
		return "", errors.New("未确认草稿箱仅增加一个条目")
	}
	for id, old := range before {
		if current, ok := after[id]; !ok || current != old {
			return "", errors.New("已有草稿条目发生变化")
		}
	}
	for id, current := range after {
		if _, exists := before[id]; !exists && current == title {
			return id, nil
		}
	}
	return "", errors.New("新增条目标题不符")
}

// Save 复用上传和输入，不进入发布提交逻辑。
func (d Draft) Save(page *rod.Page) (string, error) {
	kind, tab := "image", "上传图文"
	if d.Video != "" {
		kind, tab = "video", "上传视频"
	}
	before, err := readDrafts(page, kind)
	if err != nil {
		return "", err
	}
	if err := before.checkNew(d.Title); err != nil {
		return "", err
	}
	if _, err := newPublishAction(page, tab); err != nil {
		return "", err
	}
	if d.Video != "" {
		if err := uploadVideo(page, d.Video); err != nil {
			return "", err
		}
	} else {
		if err := uploadImages(page, d.Images); err != nil {
			return "", err
		}
		if previews, err := page.Elements(".img-preview-area .pr"); err != nil || len(previews) != len(d.Images) {
			return "", errors.New("图片预览数量不符，停止暂存")
		}
	}
	if err := fillEditor(page.GetContext(), page, d.Title, d.Content, d.Tags, nil); err != nil {
		return "", err
	}
	if d.IsOriginal {
		if err := setOriginal(page); err != nil {
			return "", err
		}
	}
	if d.IsAIGenerated {
		if err := setAIDeclaration(page); err != nil {
			return "", err
		}
	}
	if err := clickSaveDraft(page); err != nil {
		return "", err
	}
	id, err := verifySavedDraft(page, before, kind, d.Title)
	if err != nil {
		return "", fmt.Errorf("暂存结果未核实，请先用 -open-drafts 检查，勿自动重试: %w", err)
	}
	return id, nil
}

func verifySavedDraft(page *rod.Page, before draftList, kind, title string) (string, error) {
	// 暂存成功时编辑器会返回上传页并自动打开草稿箱。重新进入页面复核持久化结果。
	p := page.Timeout(creatorReadyTimeout)
	defer p.CancelTimeout()
	drawer, err := p.Element(".draft-drawer .draft-tabs")
	if err != nil {
		return "", err
	}
	if err := drawer.WaitVisible(); err != nil {
		return "", err
	}
	after, err := readDrafts(page, kind)
	if err != nil {
		return "", err
	}
	return before.verify(after, title)
}

func clickSaveDraft(page *rod.Page) error {
	widgets, err := page.Elements("xhs-publish-btn")
	if err != nil {
		return err
	}
	const selector = ".publish-page-publish-btn button.white"
	buttons, err := page.Elements(selector)
	if err != nil {
		return err
	}
	for _, widget := range widgets {
		if !isElementVisible(widget) {
			continue
		}
		root, err := widget.ShadowRoot()
		if err != nil {
			return err
		}
		inner, err := root.Elements(selector)
		if err != nil {
			return err
		}
		buttons = append(buttons, inner...)
	}
	var target *rod.Element
	for _, btn := range buttons {
		if !isElementVisible(btn) {
			continue
		}
		if target != nil {
			return errors.New("发现多个候选暂存按钮，已停止")
		}
		target = btn
	}
	if target == nil {
		return errors.New("未找到暂存按钮，已停止")
	}
	// 暂存和发布共用 closed shadow root。检查和点击必须在同一轮 DOM 操作中
	// 针对同一元素完成，避免重排后鼠标落到相邻的发布按钮。
	ok, err := target.Eval(`() => {
		if (!this.isConnected || !this.matches('button.white[type="button"]:not(:disabled):not(.bg-red):not(.disabled)') ||
			this.getAttribute('aria-disabled') === 'true' || this.textContent.trim() !== '暂存离开' ||
			!this.checkVisibility({opacityProperty:true,visibilityProperty:true})) return false;
		this.click();
		return true;
	}`)
	if err != nil {
		return fmt.Errorf("暂存状态未知，请核对草稿箱，勿重试: %w", err)
	}
	if !ok.Value.Bool() {
		return errors.New("暂存按钮不可用或文案不匹配，已停止")
	}
	return nil
}
