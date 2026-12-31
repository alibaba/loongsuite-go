// Copyright (c) 2024 Alibaba Group Holding Ltd.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package langchain

import (
	"context"
	"testing"

	"github.com/alibaba/loongsuite-go/pkg/api"
	"github.com/tmc/langchaingo/llms"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestOpenAIGenerateContentUsage(t *testing.T) {
	cases := []struct {
		name                  string
		usage                 map[string]any
		wantInput, wantOutput int64
	}{
		{"split", map[string]any{"PromptTokens": 18, "CompletionTokens": 4, "TotalTokens": 22}, 18, 4},
		{"reasoning subset", map[string]any{"PromptTokens": 18, "CompletionTokens": 4, "TotalTokens": 22, "ReasoningTokens": 3}, 18, 4},
		{"total and reasoning only", map[string]any{"TotalTokens": 22, "ReasoningTokens": 3}, 0, 0},
		{"input only", map[string]any{"PromptTokens": 18, "TotalTokens": 22}, 18, 0},
		{"output only", map[string]any{"CompletionTokens": 4, "TotalTokens": 22}, 0, 4},
		{"zero splits", map[string]any{"PromptTokens": 0, "CompletionTokens": 0, "TotalTokens": 0, "ReasoningTokens": 0}, 0, 0},
		{"invalid splits", map[string]any{"PromptTokens": "18", "CompletionTokens": -1, "TotalTokens": 22}, 0, 0},
		{"missing usage", nil, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := tracetest.NewSpanRecorder()
			provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
			t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
			ctx, _ := provider.Tracer("test").Start(context.Background(), "chat")
			call := api.NewCallContext()
			call.SetData(map[string]interface{}{"ctx": ctx, "request": langChainLLMRequest{operationName: "chat"}})
			// LangChainGo attaches the same response-level usage to each choice.
			openaiGenerateContentOnExit(call, &llms.ContentResponse{Choices: []*llms.ContentChoice{
				{GenerationInfo: tc.usage}, {GenerationInfo: tc.usage},
			}}, nil)

			spans := recorder.Ended()
			if len(spans) != 1 {
				t.Fatalf("expected one finished span, got %d", len(spans))
			}
			attrs := make(map[attribute.Key]attribute.Value)
			for _, attr := range spans[0].Attributes() {
				attrs[attr.Key] = attr.Value
			}
			for key, want := range map[attribute.Key]int64{
				"gen_ai.usage.input_tokens":  tc.wantInput,
				"gen_ai.usage.output_tokens": tc.wantOutput,
			} {
				got, present := attrs[key]
				// The shared extractor omits non-positive counts, including zero.
				if want == 0 {
					if present {
						t.Errorf("%s: expected absent, got %v", key, got)
					}
				} else if !present || got.Type() != attribute.INT64 || got.AsInt64() != want {
					t.Errorf("%s: expected int64 %d, got %v (present=%t)", key, want, got, present)
				}
			}
		})
	}
}
