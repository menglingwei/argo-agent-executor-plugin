// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const limit = 16384

var ErrTool = errors.New("tool denied or invalid")

type fileArg struct {
	Path string `json:"path" jsonschema:"description=File name or . for the workspace root"`
}

// Only the explicitly supplied flat input snapshot is visible to tools.
// Never resolve model-supplied paths against the plugin filesystem.
func validFile(name string) bool {
	return fs.ValidPath(name) && !strings.ContainsAny(name, "/\\") && !strings.HasPrefix(name, ".")
}
func (r Runner) read(_ context.Context, a fileArg) (string, error) {
	text, ok := r.Files[a.Path]
	if !ok || !validFile(a.Path) || len(text) > limit || !utf8.ValidString(text) {
		return "", ErrTool
	}
	return text, nil
}
func (r Runner) list(_ context.Context, a fileArg) (string, error) {
	if a.Path != "." || len(r.Files) > 256 {
		return "", ErrTool
	}
	names := make([]string, 0, len(r.Files))
	for name := range r.Files {
		if validFile(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	data, err := json.Marshal(names)
	if err != nil || len(data) > limit {
		return "", ErrTool
	}
	return string(data), nil
}

// Validate the complete selection before making any remote request.
func (r Runner) Selection(requested []string) ([]string, error) {
	var names []string
	for _, name := range requested {
		if name == "filesystem" {
			names = append(names, "list_files", "read_file")
		} else {
			names = append(names, name)
		}
	}
	for i, name := range names {
		local := name == "list_files" || name == "read_file"
		remote := strings.HasPrefix(name, "mcp_") && len(name) > 4 && r.MCPURL != ""
		if (!local && !remote) || !slices.Contains(r.Allowed, name) || slices.Contains(names[:i], name) {
			return nil, fmt.Errorf("%w: %q", ErrTool, name)
		}
	}
	return names, nil
}
func (r Runner) tools(ctx context.Context, names []string, session *mcp.ClientSession) ([]tool.BaseTool, error) {
	var tools []tool.BaseTool
	for _, name := range names {
		var t tool.BaseTool
		var err error
		switch name {
		case "list_files":
			t, err = utils.InferTool(name, "List the workspace. Use . for the root.", r.list)
		case "read_file":
			t, err = utils.InferTool(name, "Read a workspace file up to 16 KiB.", r.read)
		default:
			if session == nil {
				return nil, ErrTool
			}
			t, err = remote(ctx, session, name)
		}
		if err != nil {
			return nil, err
		}
		tools = append(tools, t)
	}
	return tools, nil
}
