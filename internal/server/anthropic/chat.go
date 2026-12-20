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

package anthropic

import (
	"context"
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go"
	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/tidwall/gjson"

	"github.com/neuraxes/neurouter/internal/server/shared"
	"github.com/neuraxes/neurouter/internal/util"
)

func (s *Server) handleMessageCompletion(httpCtx http.Context) error {
	var (
		respBytes    []byte
		streamServer *messageStreamServer
	)

	m := httpCtx.Middleware(func(ctx context.Context, _ any) (any, error) {
		requestBody, err := shared.ReadRequestBody(httpCtx)
		if err != nil {
			return nil, err
		}

		var anthropicReq anthropic.MessageNewParams
		if err := json.Unmarshal(requestBody, &anthropicReq); err != nil {
			return nil, kratoserrors.BadRequest("CODEC", err.Error())
		}

		req := convertChatRequestFromAnthropic(&anthropicReq)
		util.EmitEvent(ctx, s.otelLogger, util.EventServerReqReceived, requestBody)

		if httpCtx.Request().Header.Get("Accept") == "text/event-stream" ||
			gjson.GetBytes(requestBody, "stream").Bool() {
			streamServer = &messageStreamServer{
				ctx: ctx,
				sse: shared.NewSSEWriter(httpCtx, s.otelLogger != nil),
			}
			err := s.chatSvc.ChatStream(req, streamServer)
			if err != nil {
				_ = streamServer.fail(err)
			} else {
				err = streamServer.sendMessageStopEvent()
			}
			if s.otelLogger != nil {
				util.EmitEvent(ctx, s.otelLogger, util.EventServerRespSent, streamServer.sse.Bytes())
			}
			return nil, err
		}

		resp, err := s.chatSvc.Chat(ctx, req)
		if err != nil {
			return nil, err
		}
		respBytes, err = json.Marshal(convertChatResponseToAnthropic(resp))
		if err != nil {
			return nil, err
		}
		util.EmitEvent(ctx, s.otelLogger, util.EventServerRespSent, respBytes)
		return resp, nil
	})

	if _, err := m(httpCtx, nil); err != nil {
		if streamServer != nil && streamServer.sse.Started() {
			return nil
		}
		return err
	}
	if streamServer != nil {
		return nil
	}

	return httpCtx.Blob(200, "application/json", respBytes)
}
