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
	"encoding/json"

	"github.com/go-kratos/kratos/v3/transport/http"
)

// SSEWriter writes Server-Sent Events to an HTTP response, committing SSE
// headers lazily on the first write and optionally recording the raw stream for
// telemetry emission.
type SSEWriter struct {
	httpCtx  http.Context
	buffer   *bytes.Buffer
	started  bool
	writeErr error
}

// NewSSEWriter creates an SSEWriter for httpCtx. When record is true, every
// written frame is retained in memory and returned by Bytes.
func NewSSEWriter(httpCtx http.Context, record bool) *SSEWriter {
	w := &SSEWriter{httpCtx: httpCtx}
	if record {
		w.buffer = &bytes.Buffer{}
	}
	return w
}

// Started reports whether at least one SSE frame has been written.
func (w *SSEWriter) Started() bool {
	return w != nil && w.started
}

// Bytes returns the recorded SSE stream, or nil when recording is disabled.
func (w *SSEWriter) Bytes() []byte {
	if w == nil || w.buffer == nil {
		return nil
	}
	return w.buffer.Bytes()
}

// WriteData writes a data-only SSE frame ("data: <payload>\n\n").
func (w *SSEWriter) WriteData(payload []byte) error {
	data := make([]byte, 0, len(payload)+len("data: \n\n"))
	data = append(data, "data: "...)
	data = append(data, payload...)
	data = append(data, '\n', '\n')
	return w.writeRaw(data)
}

// WriteEvent writes a named SSE frame ("event: <event>\ndata: <payload>\n\n").
func (w *SSEWriter) WriteEvent(event string, payload []byte) error {
	data := make([]byte, 0, len(event)+len(payload)+len("event: \ndata: \n\n"))
	data = append(data, "event: "...)
	data = append(data, event...)
	data = append(data, '\n')
	data = append(data, "data: "...)
	data = append(data, payload...)
	data = append(data, '\n', '\n')
	return w.writeRaw(data)
}

// WriteJSONData marshals v as JSON and writes it as a data-only SSE frame.
func (w *SSEWriter) WriteJSONData(v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return w.WriteData(payload)
}

// WriteJSONEvent marshals v as JSON and writes it as a named SSE frame.
func (w *SSEWriter) WriteJSONEvent(event string, v any) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return w.WriteEvent(event, payload)
}

func (w *SSEWriter) writeRaw(data []byte) error {
	if w.writeErr != nil {
		return w.writeErr
	}
	if !w.started {
		headers := w.httpCtx.Response().Header()
		headers.Set("Content-Type", "text/event-stream")
		headers.Set("Cache-Control", "no-cache")
		headers.Set("Connection", "keep-alive")
		w.started = true
	}
	if _, err := w.httpCtx.Response().Write(data); err != nil {
		w.writeErr = err
		return err
	}
	if w.buffer != nil {
		_, _ = w.buffer.Write(data)
	}
	if flusher, ok := w.httpCtx.Response().(http.Flusher); ok {
		flusher.Flush()
	}
	return nil
}
