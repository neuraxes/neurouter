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

package shared

import (
	"bytes"
	"context"
	"io"
	nethttp "net/http"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	. "github.com/smartystreets/goconvey/convey"
)

type stubResponseWriter struct {
	headers nethttp.Header
	body    bytes.Buffer
	status  int
}

func (w *stubResponseWriter) Header() nethttp.Header      { return w.headers }
func (w *stubResponseWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *stubResponseWriter) WriteHeader(statusCode int)  { w.status = statusCode }

type flusherResponseWriter struct {
	stubResponseWriter
	flushed bool
}

func (w *flusherResponseWriter) Flush() { w.flushed = true }

type stubHTTPContext struct {
	kratoshttp.Context
	req  *nethttp.Request
	resp kratoshttp.ResponseWriter
}

func (c *stubHTTPContext) Request() *nethttp.Request           { return c.req }
func (c *stubHTTPContext) Response() kratoshttp.ResponseWriter { return c.resp }

type repeatingReader struct {
	remaining int64
}

func (r *repeatingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), r.remaining)
	for i := range n {
		p[i] = 'a'
	}
	r.remaining -= n
	return int(n), nil
}

func TestSharedHTTPHelpers(t *testing.T) {
	Convey("ReadRequestBody", t, func() {
		Convey("reads normal bodies", func() {
			req, err := nethttp.NewRequestWithContext(
				context.Background(),
				nethttp.MethodPost,
				"/",
				bytes.NewBufferString(`{"hello":"world"}`),
			)
			So(err, ShouldBeNil)

			ctx := &stubHTTPContext{
				req:  req,
				resp: &stubResponseWriter{headers: make(nethttp.Header)},
			}
			body, err := ReadRequestBody(ctx)
			So(err, ShouldBeNil)
			So(string(body), ShouldEqual, `{"hello":"world"}`)
		})

		Convey("handles nil body", func() {
			req := &nethttp.Request{}
			ctx := &stubHTTPContext{
				req:  req,
				resp: &stubResponseWriter{headers: make(nethttp.Header)},
			}
			body, err := ReadRequestBody(ctx)
			So(err, ShouldBeNil)
			So(body, ShouldBeNil)
		})

		Convey("returns 413 when body exceeds MaxRequestBodyBytes", func() {
			req, err := nethttp.NewRequestWithContext(
				context.Background(),
				nethttp.MethodPost,
				"/",
				io.NopCloser(&repeatingReader{remaining: MaxRequestBodyBytes + 1}),
			)
			So(err, ShouldBeNil)

			ctx := &stubHTTPContext{
				req:  req,
				resp: &stubResponseWriter{headers: make(nethttp.Header)},
			}
			_, err = ReadRequestBody(ctx)
			So(err, ShouldNotBeNil)
			ke := kratoserrors.FromError(err)
			So(ke.Code, ShouldEqual, nethttp.StatusRequestEntityTooLarge)
		})
	})
}
