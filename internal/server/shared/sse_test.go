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
	"errors"
	nethttp "net/http"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

type failingResponseWriter struct {
	stubResponseWriter
	failAfter int
	writes    int
	err       error
}

func (w *failingResponseWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > w.failAfter {
		return 0, w.err
	}
	return w.stubResponseWriter.Write(p)
}

func TestSSEWriter(t *testing.T) {
	Convey("Given an SSEWriter with recording enabled", t, func() {
		rw := &flusherResponseWriter{}
		rw.headers = make(nethttp.Header)
		w := NewSSEWriter(&stubHTTPContext{resp: rw}, true)

		So(w.Started(), ShouldBeFalse)
		So(rw.headers.Get("Content-Type"), ShouldBeEmpty)

		Convey("When writing JSON data and named events", func() {
			So(w.WriteJSONData(map[string]string{"ok": "1"}), ShouldBeNil)
			So(w.WriteJSONEvent("done", map[string]string{"status": "ok"}), ShouldBeNil)

			expected := "data: {\"ok\":\"1\"}\n\nevent: done\ndata: {\"status\":\"ok\"}\n\n"
			So(w.Started(), ShouldBeTrue)
			So(rw.flushed, ShouldBeTrue)
			So(rw.headers.Get("Content-Type"), ShouldEqual, "text/event-stream")
			So(rw.headers.Get("Cache-Control"), ShouldEqual, "no-cache")
			So(rw.headers.Get("Connection"), ShouldEqual, "keep-alive")
			So(rw.body.String(), ShouldEqual, expected)
			So(string(w.Bytes()), ShouldEqual, expected)
		})
	})

	Convey("Given an SSEWriter without recording or http.Flusher", t, func() {
		rw := &stubResponseWriter{headers: make(nethttp.Header)}
		w := NewSSEWriter(&stubHTTPContext{resp: rw}, false)

		So(func() {
			So(w.WriteData([]byte("[DONE]")), ShouldBeNil)
		}, ShouldNotPanic)
		So(w.Started(), ShouldBeTrue)
		So(w.Bytes(), ShouldBeNil)
		So(rw.body.String(), ShouldEqual, "data: [DONE]\n\n")
	})

	Convey("Given an SSEWriter whose underlying write fails", t, func() {
		writeErr := errors.New("broken pipe")
		rw := &failingResponseWriter{
			failAfter: 1,
			err:       writeErr,
		}
		rw.headers = make(nethttp.Header)
		w := NewSSEWriter(&stubHTTPContext{resp: rw}, true)

		So(w.WriteData([]byte("first")), ShouldBeNil)
		So(errors.Is(w.WriteData([]byte("second")), writeErr), ShouldBeTrue)
		So(errors.Is(w.WriteData([]byte("third")), writeErr), ShouldBeTrue)

		So(w.Started(), ShouldBeTrue)
		So(rw.writes, ShouldEqual, 2)
		So(string(w.Bytes()), ShouldEqual, "data: first\n\n")
	})
}
