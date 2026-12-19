// Copyright 2024 Neurouter Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/tidwall/gjson"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/util"
)

func (s *Server) handleResponses(httpCtx http.Context) (err error) {
	requestBody, err := io.ReadAll(httpCtx.Request().Body)
	if err != nil {
		return err
	}

	req, err := convertChatRequestFromOpenAIResponses(requestBody)
	if err != nil {
		return err
	}

	if gjson.GetBytes(requestBody, "stream").Bool() {
		httpCtx.Response().Header().Set("Content-Type", "text/event-stream")
		httpCtx.Response().Header().Set("Cache-Control", "no-cache")
		httpCtx.Response().Header().Set("Connection", "keep-alive")

		var streamServer *responsesStreamServer
		middleware := httpCtx.Middleware(func(ctx context.Context, req any) (any, error) {
			util.EmitEvent(ctx, s.otelLogger, util.EventServerReqReceived, requestBody)
			streamServer = &responsesStreamServer{
				ctx:     ctx,
				httpCtx: httpCtx,
			}
			if s.otelLogger != nil {
				streamServer.buffer = &bytes.Buffer{}
			}
			err := s.chatSvc.ChatStream(req.(*v1.ChatRequest), streamServer)
			if err != nil {
				_ = streamServer.fail(err)
			}
			if s.otelLogger != nil {
				util.EmitEvent(ctx, s.otelLogger, util.EventServerRespSent, streamServer.buffer.Bytes())
			}
			return nil, err
		})
		_, err = middleware(httpCtx, req)
		if streamServer != nil && streamServer.sequenceNumber > 0 {
			return nil
		}
		return err
	}

	var responseBody []byte
	middleware := httpCtx.Middleware(func(ctx context.Context, req any) (any, error) {
		util.EmitEvent(ctx, s.otelLogger, util.EventServerReqReceived, requestBody)
		resp, err := s.chatSvc.Chat(ctx, req.(*v1.ChatRequest))
		if err != nil {
			return nil, err
		}
		responseBody, err = json.Marshal(convertChatResponseToOpenAIResponses(resp))
		if err != nil {
			return nil, err
		}
		util.EmitEvent(ctx, s.otelLogger, util.EventServerRespSent, responseBody)
		return resp, nil
	})
	if _, err := middleware(httpCtx, req); err != nil {
		return err
	}
	return httpCtx.Blob(200, "application/json", responseBody)
}
