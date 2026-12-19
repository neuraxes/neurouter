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

package util

import (
	"math"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestClampIntegers(t *testing.T) {
	Convey("ClampInt64", t, func() {
		So(ClampInt64(math.MaxInt64-1), ShouldEqual, int64(math.MaxInt64-1))
		So(ClampInt64(math.MaxInt64), ShouldEqual, int64(math.MaxInt64))
		So(ClampInt64(math.MaxInt64+1), ShouldEqual, int64(math.MaxInt64))
	})

	Convey("ClampUint32", t, func() {
		So(ClampUint32(-1), ShouldEqual, 0)
		So(ClampUint32(0), ShouldEqual, 0)
		So(ClampUint32(1), ShouldEqual, 1)
		So(ClampUint32(math.MaxUint32), ShouldEqual, uint32(math.MaxUint32))
		So(ClampUint32(math.MaxUint32+1), ShouldEqual, uint32(math.MaxUint32))
	})

	Convey("ClampInt32", t, func() {
		So(ClampInt32(math.MinInt32-1), ShouldEqual, math.MinInt32)
		So(ClampInt32(math.MinInt32), ShouldEqual, math.MinInt32)
		So(ClampInt32(-1), ShouldEqual, -1)
		So(ClampInt32(math.MaxInt32), ShouldEqual, math.MaxInt32)
		So(ClampInt32(math.MaxInt32+1), ShouldEqual, math.MaxInt32)
	})

	Convey("ClampUint32ToInt32", t, func() {
		So(ClampUint32ToInt32(math.MaxInt32-1), ShouldEqual, math.MaxInt32-1)
		So(ClampUint32ToInt32(math.MaxInt32), ShouldEqual, math.MaxInt32)
		So(ClampUint32ToInt32(math.MaxInt32+1), ShouldEqual, math.MaxInt32)
	})
}
