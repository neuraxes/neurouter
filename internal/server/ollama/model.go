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

package ollama

import (
	"context"
	"encoding/json"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/server/shared"
)

func (s *Server) handleListModels(ctx http.Context) error {
	m := ctx.Middleware(func(ctx context.Context, _ any) (any, error) {
		return s.modelSvc.ListModel(ctx, &v1.ListModelRequest{})
	})
	r, err := m(ctx, nil)
	if err != nil {
		return err
	}

	resp := r.(*v1.ListModelResponse)

	ollamaResp := &ListModelsResp{}
	for _, model := range resp.Models {
		ollamaResp.Models = append(ollamaResp.Models, Model{
			Name:  model.Name,
			Model: model.Id,
		})
	}

	return ctx.Result(200, ollamaResp)
}

func (s *Server) handleShowModel(ctx http.Context) error {
	var showModelReq ShowModelReq
	m := ctx.Middleware(func(c context.Context, _ any) (any, error) {
		requestBody, err := shared.ReadRequestBody(ctx)
		if err != nil {
			return nil, err
		}

		if err := json.Unmarshal(requestBody, &showModelReq); err != nil {
			return nil, kratoserrors.BadRequest("CODEC", err.Error())
		}

		return s.modelSvc.ListModel(c, &v1.ListModelRequest{})
	})
	r, err := m(ctx, nil)
	if err != nil {
		return err
	}

	resp := r.(*v1.ListModelResponse)

	for _, model := range resp.Models {
		if model.Id == showModelReq.Model {
			detail := &ModelDetail{
				ModelInfo: map[string]any{},
			}

			if contextLength := uint64(model.ContextLength); contextLength != 0 {
				detail.ModelInfo["general.architecture"] = "general"
				detail.ModelInfo["general.context_length"] = contextLength
			}

			for _, m := range model.Modalities {
				if m == v1.Modality_MODALITY_IMAGE {
					detail.Capabilities = append(detail.Capabilities, "vision")
				}
			}

			for _, c := range model.Capabilities {
				switch c {
				case v1.Capability_CAPABILITY_EMBEDDING:
					detail.Capabilities = append(detail.Capabilities, "embedding")
				case v1.Capability_CAPABILITY_TOOL_USE:
					detail.Capabilities = append(detail.Capabilities, "tools")
				}
			}

			return ctx.Result(200, detail)
		}
	}

	return ctx.Result(404, nil)
}
