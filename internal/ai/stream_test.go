// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStreamSeparatesChoicesAndCalls(t *testing.T) {
	const stream = `: heartbeat

data:{"id":"turn","choices":[{"index":1,"delta":{"content":"other"}},{"index":0,"delta":{"reasoning_content":"r","tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"read_","arguments":"{\"path\":\""}},{"index":0,"id":"a","type":"function","function":{"name":"list","arguments":"{"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}},{"index":1,"function":{"name":"file","arguments":"note\"}"}}]},"finish_reason":"tool_calls"},{"index":1,"delta":{},"finish_reason":"length"}]}

data: {"choices":[],"usage":{"total_tokens":12}}

data: [DONE]

`
	r, err := accumulateStream(strings.NewReader(stream), "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "turn" || r.Model != "fixture" || r.Usage.TotalTokens != 12 || len(r.Choices) != 2 || r.Choices[1].Message.Content != "other" || r.Choices[1].FinishReason != "length" {
		t.Fatalf("bad stream result: %+v", r)
	}
	m := r.Choices[0].Message
	if m.ReasoningContent != "r" || len(m.ToolCalls) != 2 || m.ToolCalls[0].ID != "a" || m.ToolCalls[0].Function.Arguments != "{}" || m.ToolCalls[1].ID != "b" || m.ToolCalls[1].Index != nil || m.ToolCalls[1].Function.Name != "read_file" || m.ToolCalls[1].Function.Arguments != `{"path":"note"}` {
		t.Fatalf("bad calls: %+v", m)
	}
}

func TestRejectPartialToolStreams(t *testing.T) {
	const first = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"read","arguments":"{}"}}]}}]}` + "\n"
	const finish = `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n"
	const done = "data: [DONE]\n"
	for name, data := range map[string]string{
		"eof":           first + finish,
		"no finish":     first + done,
		"malformed":     first + "data: {\n" + finish + done,
		"server error":  first + `data: {"error":{"message":"interrupted"}}` + "\n" + finish + done,
		"changed ID":    first + `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"b"}]}}]}` + "\n" + finish + done,
		"missing index": strings.Replace(first, `"index":0,`, "", 1) + finish + done,
		"index gap":     strings.Replace(first, `"index":0`, `"index":1`, 1) + finish + done,
		"bad args":      strings.Replace(first, "{}", "{", 1) + finish + done,
		"wrong reason":  first + strings.Replace(finish, "tool_calls", "length", 1) + done,
	} {
		t.Run(name, func(t *testing.T) {
			if r, err := accumulateStream(strings.NewReader(data), "test"); err == nil || r != nil {
				t.Fatal("partial stream accepted")
			}
		})
	}
}

func TestProviderRejectsDuplicateCallIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"type":"function","id":"a","function":{"name":"write","arguments":"{}"}},{"type":"function","id":"a","function":{"name":"read","arguments":"{}"}}]}}]}`)
	}))
	defer srv.Close()
	p, err := NewProvider(ProviderConfig{BaseURL: srv.URL, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := p.ChatCompletion(context.Background(), &ChatCompletionRequest{}); err == nil || r != nil {
		t.Fatal("accepted duplicate IDs")
	}
}

func TestStreamCancellationDoesNotRetry(t *testing.T) {
	var attempts atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a"}]}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	}))
	defer srv.Close()
	p, err := NewProvider(ProviderConfig{BaseURL: srv.URL, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.ChatCompletionStream(ctx, &ChatCompletionRequest{})
	if res != nil || !errors.Is(err, context.Canceled) || attempts.Load() != 1 {
		t.Fatalf("unexpected result %v %v after %d attempts", res, err, attempts.Load())
	}
}
