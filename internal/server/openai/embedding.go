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
	"context"
	"encoding/json"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport/http"
	"github.com/openai/openai-go/v3"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/server/shared"
)

func (s *Server) handleEmbedding(httpCtx http.Context) error {
	m := httpCtx.Middleware(func(ctx context.Context, _ any) (any, error) {
		requestBody, err := shared.ReadRequestBody(httpCtx)
		if err != nil {
			return nil, err
		}

		var openAIReq openai.EmbeddingNewParams
		if err := json.Unmarshal(requestBody, &openAIReq); err != nil {
			return nil, kratoserrors.BadRequest("CODEC", err.Error())
		}

		req := convertEmbeddingReqFromOpenAI(&openAIReq)
		return s.embedSvc.Embed(ctx, req)
	})

	resp, err := m(httpCtx, nil)
	if err != nil {
		return err
	}

	openAIResp := convertEmbeddingRespToOpenAI(resp.(*v1.EmbedResponse))
	return httpCtx.Result(200, openAIResp)
}
