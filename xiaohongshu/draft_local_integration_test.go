//go:build integration

package xiaohongshu

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
)

// 只使用一次性会话和临时目录。所有页面请求由本地夹具响应。
func draftBrowser(t *testing.T, run func(*rod.Page)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	err := browser.WithDraftPage(ctx, true, func(p *rod.Page) error {
		router := p.HijackRequests()
		router.MustAdd("*", func(h *rod.Hijack) {
			h.Response.SetHeader("Content-Type", "text/html; charset=utf-8").SetBody(mockCreator)
		})
		go router.Run()
		defer router.MustStop()
		run(p)
		return nil
	})
	require.NoError(t, err)
}

func draftEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	session := filepath.Join(dir, "session.json")
	require.NoError(t, os.WriteFile(session, []byte(`[{"name":"mock","value":"local","domain":"example.invalid","path":"/"}]`), 0600))
	t.Setenv("COOKIES_PATH", session)
	t.Setenv("XHS_DRAFT_DIR", dir)
	return dir
}

func TestDraftRoundTripLocal(t *testing.T) {
	dir := draftEnv(t)
	pic := filepath.Join(dir, "card.png")
	clip := filepath.Join(dir, "clip.mp4")
	require.NoError(t, os.WriteFile(pic, []byte("\x89PNG\r\n\x1a\n"), 0600))
	require.NoError(t, os.WriteFile(clip, []byte("\x00\x00\x00\x18ftypisom"), 0600))
	image := Draft{Title: "图文稿", Content: "第一段", Images: []string{pic}}
	video := Draft{Title: "视频稿", Content: "第二段", Video: clip}
	draftBrowser(t, func(p *rod.Page) {
		for _, d := range []Draft{image, video} {
			require.NoError(t, d.Validate())
			id, err := d.Save(p)
			require.NoError(t, err)
			require.NotEmpty(t, id)
			require.Empty(t, p.MustEval(`()=>localStorage.published || ''`).Str())
		}
	})
	draftBrowser(t, func(p *rod.Page) {
		for kind, title := range map[string]string{"image": image.Title, "video": video.Title} {
			list, err := readDrafts(p, kind)
			require.NoError(t, err)
			require.Equal(t, draftList{kind + "1": title}, list)
		}
		_, err := image.Save(p)
		require.ErrorContains(t, err, "同名")
		require.Equal(t, "2", p.MustEval(`()=>localStorage.saved`).Str())
		require.Empty(t, p.MustEval(`()=>localStorage.published || ''`).Str())
	})
}

func TestDraftButtonFailsClosedLocal(t *testing.T) {
	draftEnv(t)
	draftBrowser(t, func(p *rod.Page) {
		p.MustNavigate(urlOfPublic).MustWaitLoad()
		for _, mode := range []string{"disabled", "misleading", "duplicate", "missing", "hidden", "red"} {
			p.MustEval(`mode=>{
				const b=window.saveButton;
				if(mode==='disabled') b.disabled=true;
				if(mode==='misleading') b.textContent='暂存离开并发布';
				if(mode==='duplicate') b.after(b.cloneNode(true));
				if(mode==='missing') b.remove();
				if(mode==='hidden') b.hidden=true;
				if(mode==='red') b.classList.add('bg-red');
			}`, mode)
			require.Error(t, clickSaveDraft(p), mode)
			require.Empty(t, p.MustEval(`()=>localStorage.saved || localStorage.published || ''`).Str(), mode)
			p.MustReload().MustWaitLoad()
		}
	})
}

const mockCreator = `<!DOCTYPE html><meta charset="utf-8">
<style>xhs-publish-btn {display:block} [contenteditable]{min-height:30px}</style>
<div class="creator-tab" onclick="kind='image'">上传图文</div>
<div class="creator-tab" onclick="kind='video'">上传视频</div>
<div class="draft-title-box" onclick="show('video')">草稿箱</div>
<div class="upload-content"><input class="upload-input" type=file
 onchange="document.querySelector('.img-preview-area').innerHTML+='<span class=pr></span>'"></div>
<div class="img-preview-area"></div>
<div class="d-input"><input id="title"></div><div role="textbox" contenteditable="true"></div>
<xhs-publish-btn></xhs-publish-btn>
<div class="draft-drawer" hidden>
	<div class="draft-tabs"></div><div class="draft-tip">草稿保存在当前浏览器</div><div class="draft-list"></div>
</div>
<script>
let kind='video';
function show(tab){
	document.querySelector('.draft-drawer').hidden=false;
	const tabs=document.querySelector('.draft-tabs');
	if(!tabs.children.length){
		for (const [key,name] of [['image','图文'],['video','视频']]) {
			let item=document.createElement('div');
			item.className='tab-item';item.dataset.kind=key;
			item.textContent=name+'笔记('+(localStorage[key]?1:0)+')';
			item.onclick=()=>show(key);
			tabs.append(item);
		}
	}
	for(const item of tabs.children)item.classList.toggle('active',item.dataset.kind===tab);
	document.querySelector('.draft-list').innerHTML=localStorage[tab]?
		'<div class="draft-item" data-draft-type="'+tab+'" data-draft-id="'+tab+'1"><div class="draft-title-text">'+localStorage[tab]+'</div></div>':'';
}
const root=document.querySelector('xhs-publish-btn').attachShadow({mode:'closed'});
root.innerHTML='<div class="publish-page-publish-btn"><button type="button" class="ce-btn bg-red">发布</button><button class="ce-btn white" type="button"> 暂存离开 </button></div>';
root.querySelector('.bg-red').onclick=()=>localStorage.published='1';
window.saveButton=root.querySelector('.white');
saveButton.onclick=()=>{
	localStorage.saved=String(Number(localStorage.saved||0)+1);
	localStorage[kind]=document.getElementById('title').value;
	show(kind);
};
</script>`
