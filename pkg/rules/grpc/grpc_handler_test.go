// Copyright (c) 2026 Alibaba Group Holding Ltd.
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

package grpc

import (
	"context"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc/stats"
)

func TestClientHandlersConcurrentTagConnAndTagRPC(t *testing.T) {
	tests := []struct {
		name    string
		handler stats.Handler
	}{
		{name: "new client handler", handler: NewClientNewHandler()},
		{name: "client handler", handler: NewClientHandler()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			connInfo := &stats.ConnTagInfo{
				RemoteAddr: &net.TCPAddr{IP: net.ParseIP("10.0.0.1"), Port: 8500},
			}
			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Add(2)
				go func() {
					defer wg.Done()
					for j := 0; j < 200; j++ {
						tt.handler.TagConn(ctx, connInfo)
					}
				}()
				go func() {
					defer wg.Done()
					for j := 0; j < 200; j++ {
						tt.handler.TagRPC(ctx, &stats.RPCTagInfo{
							FullMethodName: "/features.tfs.Predict/Predict",
						})
					}
				}()
			}
			wg.Wait()
		})
	}
}

func TestServerHandlerConcurrentTagConnAndTagRPC(t *testing.T) {
	handler := NewServerHandler()
	baseCtx := context.Background()
	connCtx := handler.TagConn(baseCtx, &stats.ConnTagInfo{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP("10.0.0.2"), Port: 8500},
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				handler.TagConn(baseCtx, &stats.ConnTagInfo{
					LocalAddr: &net.TCPAddr{IP: net.ParseIP("10.0.0.3"), Port: 8500},
				})
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				handler.TagRPC(connCtx, &stats.RPCTagInfo{
					FullMethodName: "/features.tfs.Predict/Predict",
				})
			}
		}()
	}
	wg.Wait()
}

func TestHandlersIgnoreNilAddresses(t *testing.T) {
	ctx := context.Background()
	handlers := []stats.Handler{
		NewClientNewHandler(),
		NewClientHandler(),
		NewServerHandler(),
	}
	for _, handler := range handlers {
		handler.TagConn(ctx, &stats.ConnTagInfo{})
	}
}
