package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestSaveDraftTool(t *testing.T) {
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server, err := InitMCPServer(&AppServer{xiaohongshuService: NewXiaohongshuService()}).Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "draft-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
		if tool.Name == "save_draft" {
			schema, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			for _, param := range []string{"images", "video", "tags", "is_original", "is_ai_generated"} {
				require.Contains(t, string(schema), param)
			}
			require.NotContains(t, string(schema), "visibility")
			require.NotContains(t, string(schema), "schedule_at")
		}
	}
	for _, name := range []string{"save_draft", "publish_content", "publish_with_video"} {
		require.True(t, names[name])
	}
	for _, tc := range []struct{ args, want string }{
		{`{"title":"t","content":"c"}`, "二选一"},
		{`{"title":"t","content":"c","images":["/a"],"video":"/b"}`, "二选一"},
		{`{"title":"t","content":"c","video":"relative.mp4"}`, "绝对路径"},
		{`{"title":"t","content":"c","video":"relative.mp4","visibility":"公开可见"}`, "validating"},
		{`{"title":"t","content":"c","images":["a"],"schedule_at":"now"}`, "validating"},
	} {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "save_draft", Arguments: json.RawMessage(tc.args)})
		require.NoError(t, err)
		require.True(t, res.IsError)
		require.Contains(t, res.Content[0].(*mcp.TextContent).Text, tc.want)
	}
}
