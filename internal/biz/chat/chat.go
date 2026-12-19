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

package chat

import (
	"context"
	"errors"
	"log/slog"

	"go.opentelemetry.io/otel/semconv/v1.41.0/genaiconv"

	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/biz/observability"
	"github.com/neuraxes/neurouter/internal/biz/repository"
)

type UseCase interface {
	Chat(ctx context.Context, req *entity.ChatRequest) (*entity.ChatResponse, error)
	ChatStream(ctx context.Context, req *entity.ChatRequest, stream repository.ChatStreamServer) error
}

type chatUseCase struct {
	elector      Elector
	instrumenter *observability.GenAIInstrumenter
	log          *slog.Logger
}

func NewChatUseCase(
	elector Elector,
	instrumenter *observability.GenAIInstrumenter,
	logger *slog.Logger,
) UseCase {
	return &chatUseCase{
		elector:      elector,
		instrumenter: instrumenter,
		log:          logger,
	}
}

func (uc *chatUseCase) Chat(ctx context.Context, req *entity.ChatRequest) (resp *entity.ChatResponse, err error) {
	requestedModel := req.GetModel()
	model, err := uc.elector.ElectForChat(ctx, req)
	if err != nil {
		return
	}
	defer model.Close()

	target := model.GenAITarget()
	target.RequestedModel = requestedModel
	ctx, invocation := uc.instrumenter.Start(
		ctx,
		genaiconv.OperationNameChat,
		target,
		requestAttrs(req, false)...,
	)
	defer func() { invocation.End(genaiResult(resp), err) }()

	resp, err = uc.chatWithRecovery(ctx, model.ChatRepo(), req)
	if err != nil {
		return
	}

	model.RecordUsage(ctx, resp.Statistics)
	if printErr := uc.printChat(req, resp); printErr != nil {
		uc.log.ErrorContext(ctx, "failed to log chat", "error", printErr)
	}
	return
}

func (uc *chatUseCase) ChatStream(
	ctx context.Context,
	req *entity.ChatRequest,
	server repository.ChatStreamServer,
) (err error) {
	requestedModel := req.GetModel()
	model, err := uc.elector.ElectForChat(ctx, req)
	if err != nil {
		return err
	}
	defer model.Close()

	reducer := NewEventReducer(uc.log)

	target := model.GenAITarget()
	target.RequestedModel = requestedModel
	ctx, invocation := uc.instrumenter.Start(
		ctx,
		genaiconv.OperationNameChat,
		target,
		requestAttrs(req, true)...,
	)
	// A cancelled stream is reported to the caller as a success, so the observed
	// outcome cannot be derived from the returned error alone.
	var cancelErr error
	defer func() {
		observedErr := err
		if observedErr == nil {
			observedErr = cancelErr
		}
		// Report what the reducer accumulated so that a stream failing halfway
		// still carries its partial usage and response metadata.
		invocation.End(genaiResult(reducer.Resp()), observedErr)
	}()

	firstChunkReceived := false
	for event, streamErr := range uc.chatStreamWithRecovery(ctx, model.ChatRepo(), req) {
		if streamErr != nil {
			return streamErr
		}

		if !firstChunkReceived {
			invocation.FirstChunk()
			firstChunkReceived = true
		}

		reducer.Reduce(event)

		if errors.Is(ctx.Err(), context.Canceled) {
			cancelErr = ctx.Err()
			break
		}

		if err = server.Send(event); err != nil {
			break
		}
	}

	// Upstream usage counts even when the client cannot receive the last event.
	finalResp := reducer.Resp()
	model.RecordUsage(ctx, finalResp.Statistics)
	if err != nil {
		return err
	}
	if printErr := uc.printChat(req, finalResp); printErr != nil {
		uc.log.ErrorContext(ctx, "failed to log chat", "error", printErr)
	}
	return nil
}
