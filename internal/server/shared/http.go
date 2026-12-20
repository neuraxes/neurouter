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
	"io"
	nethttp "net/http"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport/http"
)

// MaxRequestBodyBytes bounds inbound compatibility HTTP request bodies to
// prevent unbounded memory allocation while remaining above upstream multimodal
// payload limits.
const MaxRequestBodyBytes int64 = 64 << 20

// ReadRequestBody reads the HTTP request body up to MaxRequestBodyBytes.
func ReadRequestBody(ctx http.Context) ([]byte, error) {
	if ctx.Request().Body == nil {
		return nil, nil
	}
	reader := nethttp.MaxBytesReader(ctx.Response(), ctx.Request().Body, MaxRequestBodyBytes)
	body, err := io.ReadAll(reader)
	if err != nil {
		if _, ok := errors.AsType[*nethttp.MaxBytesError](err); ok {
			return nil, kratoserrors.New(
				nethttp.StatusRequestEntityTooLarge,
				"REQUEST_TOO_LARGE",
				err.Error(),
			)
		}
		return nil, err
	}
	return body, nil
}
