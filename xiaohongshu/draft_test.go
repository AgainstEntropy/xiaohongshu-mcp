package xiaohongshu

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDraftLocalMedia(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.jpg")
	d := Draft{Title: "稿件", Content: "正文", Images: []string{path}}
	require.Error(t, d.Validate())
	require.NoError(t, os.WriteFile(path, []byte("not an image"), 0600))
	require.Error(t, d.Validate())
	require.NoError(t, os.WriteFile(path, []byte("\xff\xd8\xff\xe0"), 0600))
	require.NoError(t, d.Validate())
	d.Images = append(d.Images, path+".missing")
	require.Error(t, d.Validate())
	d.Images = nil
	d.Video = path
	require.Error(t, d.Validate())
}

func TestDraftVerification(t *testing.T) {
	before := draftList{"1": "旧稿"}
	require.Error(t, before.checkNew("旧稿"))
	require.NoError(t, before.checkNew("新稿"))
	for _, after := range []draftList{
		{}, before, {"1": "新稿"}, {"1": "旧稿", "2": "错稿"},
		{"1": "被改", "2": "新稿"}, {"2": "新稿", "3": "新稿"}, {"1": "旧稿", "2": "新稿", "3": "新稿"},
	} {
		_, err := before.verify(after, "新稿")
		require.Error(t, err)
	}
	id, err := before.verify(draftList{"1": "旧稿", "2": "新稿"}, "新稿")
	require.NoError(t, err)
	require.Equal(t, "2", id)
	full := draftList{}
	for i := range 100 {
		full[strconv.Itoa(i)] = "标题"
	}
	require.Error(t, full.checkNew("新稿"))
}
