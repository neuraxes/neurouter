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
	"errors"
	"net/http"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
	"google.golang.org/protobuf/proto"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/mock/openai"
)

type responsesTestChatServer struct {
	v1.ChatServer
	chatFunc       func(context.Context, *v1.ChatRequest) (*v1.ChatResponse, error)
	chatStreamFunc func(*v1.ChatRequest, v1.Chat_ChatStreamServer) error
}

func (s *responsesTestChatServer) Chat(ctx context.Context, req *v1.ChatRequest) (*v1.ChatResponse, error) {
	return s.chatFunc(ctx, req)
}

func (s *responsesTestChatServer) ChatStream(req *v1.ChatRequest, stream v1.Chat_ChatStreamServer) error {
	return s.chatStreamFunc(req, stream)
}

func TestHandleResponses(t *testing.T) {
	Convey("Given a non-stream Responses request", t, func() {
		server := &Server{chatSvc: &responsesTestChatServer{
			chatFunc: func(_ context.Context, req *v1.ChatRequest) (*v1.ChatResponse, error) {
				expected := proto.Clone(mock.ResponsesText.ChatRequest).(*v1.ChatRequest)
				expected.Id = ""
				So(proto.Equal(req, expected), ShouldBeTrue)
				return mock.ResponsesText.ChatResponse, nil
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/responses",
			bytes.NewReader(mock.ResponsesText.Request),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		So(server.handleResponses(httpCtx), ShouldBeNil)

		Convey("Then the handler returns a Responses JSON object", func() {
			So(httpCtx.statusCode, ShouldEqual, http.StatusOK)
			So(httpCtx.headers.Get("Content-Type"), ShouldEqual, "application/json")
			var response responsesResponse
			So(json.Unmarshal(httpCtx.body.Bytes(), &response), ShouldBeNil)
			So(response.ID, ShouldEqual, mock.ResponsesText.ChatResponse.Message.Id)
			So(response.Object, ShouldEqual, "response")
			So(response.Status, ShouldEqual, "completed")
			So(response.Output, ShouldHaveLength, 2)
		})
	})

	Convey("Given a streaming Responses request", t, func() {
		requestBody := []byte(`{"model":"gpt-5","input":"hello","stream":true}`)
		server := &Server{chatSvc: &responsesTestChatServer{
			chatStreamFunc: func(req *v1.ChatRequest, stream v1.Chat_ChatStreamServer) error {
				So(req.Model, ShouldEqual, "gpt-5")
				So(req.Messages, ShouldHaveLength, 1)
				for _, event := range []*v1.ChatEvent{
					v1.NewChatEvent("request-1", v1.NewMessageStartEvent("resp-1", "gpt-5")),
					v1.NewChatEvent("request-1", v1.NewContentStartTextEvent(0, v1.ContentPhase_CONTENT_PHASE_NORMAL)),
					v1.NewChatEvent("request-1", v1.NewContentDeltaTextEvent(0, "hello")),
					v1.NewChatEvent("request-1", v1.NewContentStopEvent(0)),
					v1.NewChatEvent("request-1", v1.NewMessageStopEvent(v1.ChatStatus_CHAT_STATUS_COMPLETED)),
				} {
					if err := stream.Send(event); err != nil {
						return err
					}
				}
				return nil
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/responses",
			bytes.NewReader(requestBody),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		So(server.handleResponses(httpCtx), ShouldBeNil)

		Convey("Then the handler returns Responses SSE without a DONE sentinel", func() {
			So(httpCtx.headers.Get("Content-Type"), ShouldEqual, "text/event-stream")
			So(httpCtx.body.String(), ShouldContainSubstring, "event: response.created")
			So(httpCtx.body.String(), ShouldContainSubstring, "event: response.completed")
			So(httpCtx.body.String(), ShouldNotContainSubstring, "[DONE]")
		})
	})

	Convey("Given a streaming Responses request that fails before starting", t, func() {
		upstreamErr := errors.New("upstream unavailable")
		requestBody := []byte(`{"model":"gpt-5","input":"hello","stream":true}`)
		server := &Server{chatSvc: &responsesTestChatServer{
			chatStreamFunc: func(*v1.ChatRequest, v1.Chat_ChatStreamServer) error {
				return upstreamErr
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/responses",
			bytes.NewReader(requestBody),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		err = server.handleResponses(httpCtx)

		Convey("Then the error is returned without setting SSE headers", func() {
			So(errors.Is(err, upstreamErr), ShouldBeTrue)
			So(httpCtx.headers.Get("Content-Type"), ShouldBeEmpty)
		})
	})

	Convey("Given a streaming Responses request that fails after starting", t, func() {
		requestBody := []byte(`{"model":"gpt-5","input":"hello","stream":true}`)
		server := &Server{chatSvc: &responsesTestChatServer{
			chatStreamFunc: func(_ *v1.ChatRequest, stream v1.Chat_ChatStreamServer) error {
				if err := stream.Send(
					v1.NewChatEvent("request-1", v1.NewMessageStartEvent("resp-1", "gpt-5")),
				); err != nil {
					return err
				}
				return errors.New("responses stream error rate_limit_exceeded: Exceeded token rate limit")
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/responses",
			bytes.NewReader(requestBody),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		So(server.handleResponses(httpCtx), ShouldBeNil)

		Convey("Then the handler closes the SSE stream with a response.failed event", func() {
			parsed := parseResponsesSSEEvents(httpCtx.body.String())
			So(parsed, ShouldHaveLength, 3)
			So(parsed[0].typeName, ShouldEqual, "response.created")
			So(parsed[1].typeName, ShouldEqual, "response.in_progress")
			So(parsed[2].typeName, ShouldEqual, "response.failed")
			terminal := parsed[2].data["response"].(map[string]any)
			So(terminal["status"], ShouldEqual, "failed")
			errObj := terminal["error"].(map[string]any)
			So(errObj["code"], ShouldEqual, "server_error")
			So(errObj["message"], ShouldEqual, "responses stream error rate_limit_exceeded: Exceeded token rate limit")
		})
	})
}
