// Copyright (c) 2025 Alibaba Group Holding Ltd.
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

package eino

import (
	"context"
	"testing"
	"time"

	"github.com/alibaba/loongsuite-go/pkg/inst-api-semconv/instrumenter/ai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric/noop"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestEinoModelUsage(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previousTP := otel.GetTracerProvider()
	previousInstrument := einoLLMInstrument
	otel.SetTracerProvider(tp)
	mp := noop.NewMeterProvider()
	ai.InitAIMetrics(mp.Meter("test"))
	einoLLMInstrument = BuildEinoLLMInstrumenter()
	t.Cleanup(func() {
		einoLLMInstrument = previousInstrument
		otel.SetTracerProvider(previousTP)
		_ = tp.Shutdown(context.Background())
	})
	cases := []struct {
		name    string
		stream  bool
		usage   *model.TokenUsage
		want    [3]int64
		present bool
	}{
		{"nonstream counts", false, &model.TokenUsage{PromptTokens: 53, CompletionTokens: 1, TotalTokens: 54}, [3]int64{53, 1, 54}, true},
		{"nonstream zero", false, &model.TokenUsage{}, [3]int64{}, true},
		{"nonstream absent", false, nil, [3]int64{}, false},
		{"stream counts", true, &model.TokenUsage{PromptTokens: 33, CompletionTokens: 4, TotalTokens: 37}, [3]int64{33, 4, 37}, true},
		{"stream zero", true, &model.TokenUsage{}, [3]int64{}, true},
		{"stream absent", true, nil, [3]int64{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(recorder.Ended())
			handler := einoModelCallHandler(ChatModelConfig{})
			ctx := handler.OnStart(context.Background(), nil, nil)
			output := &model.CallbackOutput{TokenUsage: tc.usage}
			if tc.stream {
				handler.OnEndWithStreamOutput(ctx, nil, schema.StreamReaderFromArray([]*model.CallbackOutput{{}, output, {}}))
			} else {
				handler.OnEnd(ctx, nil, output)
			}
			deadline := time.Now().Add(2 * time.Second)
			for len(recorder.Ended()) == before && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			spans := recorder.Ended()
			if len(spans) != before+1 {
				t.Fatalf("expected one completed span, got %d", len(spans)-before)
			}
			attrs := map[attribute.Key]attribute.Value{}
			for _, a := range spans[before].Attributes() {
				attrs[a.Key] = a.Value
			}
			for i, key := range []attribute.Key{"gen_ai.usage.input_tokens", "gen_ai.usage.output_tokens", "gen_ai.usage.total_tokens"} {
				got, ok := attrs[key]
				if ok != tc.present || (ok && (got.Type() != attribute.INT64 || got.AsInt64() != tc.want[i])) {
					t.Errorf("%s: got %v (present=%v), want %d (present=%v)", key, got, ok, tc.want[i], tc.present)
				}
			}
		})
	}
}
