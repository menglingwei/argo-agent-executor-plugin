// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type remoteTool struct {
	session *mcp.ClientSession
	info    *schema.ToolInfo
}

func (t remoteTool) Info(context.Context) (*schema.ToolInfo, error) { return t.info, nil }
func (t remoteTool) InvokableRun(ctx context.Context, raw string, _ ...tool.Option) (string, error) {
	var args map[string]any
	if len(raw) > limit || json.Unmarshal([]byte(raw), &args) != nil || args == nil {
		return "", ErrTool
	}
	res, err := t.session.CallTool(ctx, &mcp.CallToolParams{Name: strings.TrimPrefix(t.info.Name, "mcp_"), Arguments: args})
	if err != nil || res.IsError {
		return "", ErrTool
	}
	var out strings.Builder
	for _, c := range res.Content {
		text, ok := c.(*mcp.TextContent)
		if !ok || out.Len()+len(text.Text) > limit {
			return "", ErrTool
		}
		out.WriteString(text.Text)
	}
	if out.Len() == 0 {
		return "", ErrTool
	}
	return out.String(), nil
}

// Discovery can supply schemas but cannot grant additional capabilities.
func connect(ctx context.Context, endpoint string) (*mcp.ClientSession, error) {
	if endpoint == "" {
		return nil, ErrTool
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "argo-workflows-agent-executor-plugin", Version: "0.3.0"}, nil)
	httpClient := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: httpClient, MaxRetries: -1}, nil)
}
func remote(ctx context.Context, session *mcp.ClientSession, name string) (tool.BaseTool, error) {
	for t, err := range session.Tools(ctx, nil) {
		if err != nil {
			return nil, ErrTool
		}
		if "mcp_"+t.Name != name {
			continue
		}
		if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
			return nil, ErrTool
		}
		raw, err := json.Marshal(t.InputSchema)
		var params jsonschema.Schema
		if err != nil || len(raw)+len(t.Description) > limit || json.Unmarshal(raw, &params) != nil {
			return nil, ErrTool
		}
		return remoteTool{session, &schema.ToolInfo{Name: name, Desc: t.Description, ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&params)}}, nil
	}
	return nil, ErrTool
}
