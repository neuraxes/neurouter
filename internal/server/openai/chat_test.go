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
	"errors"
	"io"
	"net/http"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	. "github.com/smartystreets/goconvey/convey"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
)

type trackingReadCloser struct {
	io.Reader
	read bool
}

func (r *trackingReadCloser) Read(p []byte) (int, error) {
	r.read = true
	return r.Reader.Read(p)
}

func (r *trackingReadCloser) Close() error { return nil }

func TestHandleChatCompletion(t *testing.T) {
	Convey("Given middleware that rejects unauthenticated requests", t, func() {
		authErr := kratoserrors.Unauthorized("UNAUTHORIZED", "missing token")
		body := &trackingReadCloser{Reader: bytes.NewBufferString(`{"model":"gpt-4","stream":true}`)}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "/v1/chat/completions", body)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		httpCtx.middleware = func(middleware.Handler) middleware.Handler {
			return func(context.Context, any) (any, error) {
				return nil, authErr
			}
		}

		server := &Server{chatSvc: &responsesTestChatServer{}}
		err = server.handleChatCompletion(httpCtx)

		Convey("Then the handler returns the auth error without reading the body or setting SSE headers", func() {
			So(errors.Is(err, authErr), ShouldBeTrue)
			So(body.read, ShouldBeFalse)
			So(httpCtx.headers.Get("Content-Type"), ShouldBeEmpty)
		})
	})

	Convey("Given an invalid JSON body", t, func() {
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/chat/completions",
			bytes.NewBufferString(`{invalid`),
		)
		So(err, ShouldBeNil)

		middlewareRan := false
		httpCtx := newResponsesTestHTTPContext(req)
		httpCtx.middleware = func(next middleware.Handler) middleware.Handler {
			return func(ctx context.Context, r any) (any, error) {
				middlewareRan = true
				return next(ctx, r)
			}
		}

		server := &Server{chatSvc: &responsesTestChatServer{}}
		err = server.handleChatCompletion(httpCtx)

		Convey("Then decoding runs inside middleware and returns 400 Bad Request", func() {
			So(middlewareRan, ShouldBeTrue)
			So(kratoserrors.FromError(err).Code, ShouldEqual, http.StatusBadRequest)
			So(httpCtx.headers.Get("Content-Type"), ShouldBeEmpty)
		})
	})

	Convey("Given a streaming request that fails before emitting any chunk", t, func() {
		upstreamErr := errors.New("upstream unavailable")
		server := &Server{chatSvc: &responsesTestChatServer{
			chatStreamFunc: func(*v1.ChatRequest, v1.Chat_ChatStreamServer) error {
				return upstreamErr
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/chat/completions",
			bytes.NewBufferString(`{"model":"gpt-4","messages":[{"role":"user","content":"hi"}],"stream":true}`),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		err = server.handleChatCompletion(httpCtx)

		Convey("Then the error is returned without setting SSE headers", func() {
			So(errors.Is(err, upstreamErr), ShouldBeTrue)
			So(httpCtx.headers.Get("Content-Type"), ShouldBeEmpty)
		})
	})

	Convey("Given a streaming request that fails after emitting a chunk", t, func() {
		upstreamErr := errors.New("stream broken")
		var observedErr error
		server := &Server{chatSvc: &responsesTestChatServer{
			chatStreamFunc: func(_ *v1.ChatRequest, stream v1.Chat_ChatStreamServer) error {
				if err := stream.Send(
					v1.NewChatEvent("req-1", v1.NewMessageStartEvent("msg-1", "gpt-4")),
				); err != nil {
					return err
				}
				return upstreamErr
			},
		}}
		req, err := http.NewRequestWithContext(
			context.Background(),
			http.MethodPost,
			"/v1/chat/completions",
			bytes.NewBufferString(`{"model":"gpt-4","messages":[{"role":"user","content":"hi"}],"stream":true}`),
		)
		So(err, ShouldBeNil)

		httpCtx := newResponsesTestHTTPContext(req)
		httpCtx.middleware = func(next middleware.Handler) middleware.Handler {
			return func(ctx context.Context, r any) (any, error) {
				out, mwErr := next(ctx, r)
				observedErr = mwErr
				return out, mwErr
			}
		}

		err = server.handleChatCompletion(httpCtx)

		Convey(
			"Then middleware observes the error and the stream emits an OpenAI error event",
			func() {
				So(errors.Is(observedErr, upstreamErr), ShouldBeTrue)
				So(err, ShouldBeNil)
				So(httpCtx.headers.Get("Content-Type"), ShouldEqual, "text/event-stream")
				parsed := parseResponsesSSEEvents(httpCtx.body.String())
				So(parsed, ShouldHaveLength, 2)
				errObj, ok := parsed[1].data["error"].(map[string]any)
				So(ok, ShouldBeTrue)
				So(errObj["type"], ShouldEqual, "server_error")
				So(errObj["message"], ShouldEqual, "stream broken")
			},
		)
	})
}
