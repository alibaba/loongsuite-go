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

package openai_go_v2

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/alibaba/loongsuite-go/pkg/api"
	openai "github.com/openai/openai-go/v2"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

type embeddingTestCall struct {
	api.CallContext
	data interface{}
}

func (c *embeddingTestCall) GetData() interface{} { return c.data }

type embeddingTestSpan struct {
	trace.Span
	attrs  map[attribute.Key]attribute.Value
	status codes.Code
	ended  bool
}

func (s *embeddingTestSpan) SetAttributes(kv ...attribute.KeyValue) {
	for _, a := range kv {
		s.attrs[a.Key] = a.Value
	}
}
func (s *embeddingTestSpan) SetStatus(c codes.Code, _ string) { s.status = c }
func (s *embeddingTestSpan) End(...trace.SpanEndOption)       { s.ended = true }

func runEmbeddingExit(t *testing.T, payload string, err error) *embeddingTestSpan {
	t.Helper()
	s := &embeddingTestSpan{attrs: map[attribute.Key]attribute.Value{}}
	c := &embeddingTestCall{data: map[string]interface{}{"span": trace.Span(s), "start": time.Now().UnixMilli()}}
	var resp *openai.CreateEmbeddingResponse
	if payload != "" {
		resp = &openai.CreateEmbeddingResponse{}
		if e := json.Unmarshal([]byte(payload), resp); e != nil {
			t.Fatal(e)
		}
	}
	newEmbeddingsOnExit(c, resp, err)
	return s
}

func TestEmbeddingsDoNotReportTotalTokensAsOutput(t *testing.T) {
	old := instrumentationEnabled
	instrumentationEnabled = true
	defer func() { instrumentationEnabled = old }()

	for _, tc := range []struct {
		name         string
		payload      string
		input, total int64
	}{
		{"normal", `{"model":"text-embedding-3-small","data":[],"usage":{"prompt_tokens":8,"total_tokens":8}}`, 8, 8},
		{"zero", `{"model":"text-embedding-3-small","data":[],"usage":{"prompt_tokens":0,"total_tokens":0}}`, 0, 0},
		{"missing usage", `{"model":"text-embedding-3-small","data":[]}`, 0, 0},
		{"different totals", `{"model":"text-embedding-3-small","data":[],"usage":{"prompt_tokens":5,"total_tokens":9}}`, 5, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := runEmbeddingExit(t, tc.payload, nil)
			if v, ok := s.attrs["gen_ai.usage.output_tokens"]; ok {
				t.Errorf("embedding span reported output tokens: %v", v.AsInterface())
			}
			for k, want := range map[attribute.Key]int64{"gen_ai.usage.input_tokens": tc.input, "gen_ai.usage.total_tokens": tc.total} {
				v, ok := s.attrs[k]
				if !ok || v.AsInt64() != want {
					t.Errorf("%s = %v (present %v), want %d", k, v.AsInterface(), ok, want)
				}
			}
			if !s.ended {
				t.Error("span was not ended")
			}
		})
	}

	t.Run("error without response", func(t *testing.T) {
		s := runEmbeddingExit(t, "", errors.New("request failed"))
		if !s.ended || s.status != codes.Error {
			t.Errorf("ended=%v status=%v", s.ended, s.status)
		}
		if _, ok := s.attrs["gen_ai.usage.output_tokens"]; ok {
			t.Error("unexpected output tokens")
		}
	})
	t.Run("error with response", func(t *testing.T) {
		s := runEmbeddingExit(t, `{"usage":{"prompt_tokens":3,"total_tokens":3}}`, errors.New("partial failure"))
		if !s.ended || s.status != codes.Error {
			t.Errorf("ended=%v status=%v", s.ended, s.status)
		}
		if _, ok := s.attrs["gen_ai.usage.output_tokens"]; ok {
			t.Error("unexpected output tokens")
		}
	})
}
