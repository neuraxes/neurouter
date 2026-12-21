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

package conf

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/config"
	"github.com/go-kratos/kratos/v3/config/env"
	"github.com/go-kratos/kratos/v3/config/file"
	. "github.com/smartystreets/goconvey/convey"
	"google.golang.org/protobuf/proto"
)

func waitForUpstream(ch <-chan *Upstream, match func(*Upstream) bool) (*Upstream, bool) {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case u := <-ch:
			if match(u) {
				return u, true
			}
		case <-timer.C:
			return nil, false
		}
	}
}

func waitForString(ch <-chan string, want string) bool {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case got := <-ch:
			if got == want {
				return true
			}
		case <-timer.C:
			return false
		}
	}
}

func TestNewConfig(t *testing.T) {
	Convey("Test NewConfig upstream watching", t, func() {
		dir := t.TempDir()
		t.Setenv("NEUROUTER_TEST_API_KEY", "secret-key")

		configPath := filepath.Join(dir, "config.yaml")
		err := os.WriteFile(configPath, []byte("server:\n  http:\n    addr: \":8000\"\n"), 0o600)
		So(err, ShouldBeNil)

		c := NewConfig(
			file.NewSource(dir),
			env.NewSource("NEUROUTER"),
		)
		defer c.Close()

		So(c.Load(), ShouldBeNil)

		// Startup without upstream config should succeed with an empty Upstream.
		initial, err := config.Get[Upstream](c, "upstream")
		So(err, ShouldBeNil)
		So(initial.GetConfigs(), ShouldBeEmpty)
		So(initial.GetAliases(), ShouldBeEmpty)

		updates := make(chan *Upstream, 16)
		err = c.Watch("upstream", func(_ string, v config.Value) {
			var u Upstream
			if scanErr := v.Scan(&u); scanErr == nil {
				updates <- &u
			}
		})
		So(err, ShouldBeNil)

		addrUpdates := make(chan string, 8)
		err = c.Watch("server.http.addr", func(_ string, v config.Value) {
			if addr, strErr := v.String(); strErr == nil {
				addrUpdates <- addr
			}
		})
		So(err, ShouldBeNil)

		// Creating upstream.yaml after startup should trigger Watch and resolve env vars.
		upstreamPath := filepath.Join(dir, "upstream.yaml")
		err = os.WriteFile(upstreamPath, []byte(`upstream:
  configs:
    - name: openai
      open_ai:
        api_key: "${TEST_API_KEY}"
      models:
        - id: gpt-4
          capabilities: [CAPABILITY_CHAT]
  aliases:
    - id: default
      actual:
        upstream: openai
        model: gpt-4
`), 0o600)
		So(err, ShouldBeNil)

		got, ok := waitForUpstream(updates, func(u *Upstream) bool {
			return len(u.GetConfigs()) == 1 && len(u.GetAliases()) == 1
		})
		So(ok, ShouldBeTrue)
		expected := &Upstream{
			Configs: []*UpstreamConfig{
				{
					Name: "openai",
					Models: []*Model{
						{
							Id:           "gpt-4",
							Capabilities: []Capability{Capability_CAPABILITY_CHAT},
						},
					},
					Config: &UpstreamConfig_OpenAi{
						OpenAi: &OpenAIConfig{ApiKey: "secret-key"},
					},
				},
			},
			Aliases: []*AliasConfig{
				{
					Id: "default",
					Actual: &AliasConfig_ActualConfig{
						Upstream: "openai",
						Model:    "gpt-4",
					},
				},
			},
		}
		So(proto.Equal(got, expected), ShouldBeTrue)

		// Removing the aliases section completely should clear aliases rather than keeping stale keys.
		err = os.WriteFile(upstreamPath, []byte(`upstream:
  configs:
    - name: openai
      open_ai:
        api_key: "${TEST_API_KEY}"
      models:
        - id: gpt-4
          capabilities: [CAPABILITY_CHAT]
`), 0o600)
		So(err, ShouldBeNil)

		got, ok = waitForUpstream(updates, func(u *Upstream) bool {
			return len(u.GetConfigs()) == 1 && len(u.GetAliases()) == 0
		})
		So(ok, ShouldBeTrue)
		So(got.GetAliases(), ShouldBeEmpty)

		// Non-map upstream values should be rejected by mergeConfig without poisoning state or Watch.
		err = os.WriteFile(upstreamPath, []byte("upstream: []\n"), 0o600)
		So(err, ShouldBeNil)
		time.Sleep(50 * time.Millisecond)

		current, err := config.Get[Upstream](c, "upstream")
		So(err, ShouldBeNil)
		So(len(current.GetConfigs()), ShouldEqual, 1)
		So(current.GetConfigs()[0].GetName(), ShouldEqual, "openai")

		// Clearing upstream with YAML null should emit an empty Upstream and keep Watch active.
		err = os.WriteFile(upstreamPath, []byte("upstream:\n"), 0o600)
		So(err, ShouldBeNil)

		got, ok = waitForUpstream(updates, func(u *Upstream) bool {
			return len(u.GetConfigs()) == 0
		})
		So(ok, ShouldBeTrue)
		So(got.GetConfigs(), ShouldBeEmpty)

		// Invalid YAML should be ignored without breaking subsequent valid updates.
		err = os.WriteFile(upstreamPath, []byte("upstream:\n  configs: [\n"), 0o600)
		So(err, ShouldBeNil)
		time.Sleep(50 * time.Millisecond)

		err = os.WriteFile(upstreamPath, []byte(`upstream:
  configs:
    - name: anthropic
      anthropic:
        api_key: "ak-1"
      models:
        - id: claude-3
          capabilities: [CAPABILITY_CHAT]
`), 0o600)
		So(err, ShouldBeNil)

		got, ok = waitForUpstream(updates, func(u *Upstream) bool {
			return len(u.GetConfigs()) == 1 && u.GetConfigs()[0].GetName() == "anthropic"
		})
		So(ok, ShouldBeTrue)
		So(got.GetConfigs()[0].GetAnthropic().GetApiKey(), ShouldEqual, "ak-1")

		// Updating an unrelated file should preserve the current upstream config.
		err = os.WriteFile(configPath, []byte("server:\n  http:\n    addr: \":8080\"\n"), 0o600)
		So(err, ShouldBeNil)
		So(waitForString(addrUpdates, ":8080"), ShouldBeTrue)

		current, err = config.Get[Upstream](c, "upstream")
		So(err, ShouldBeNil)
		So(len(current.GetConfigs()), ShouldEqual, 1)
		So(current.GetConfigs()[0].GetName(), ShouldEqual, "anthropic")
	})
}

func TestMergeConfig(t *testing.T) {
	Convey("Test mergeConfig", t, func() {
		Convey("should reject invalid dst or src types", func() {
			So(mergeConfig("bad", map[string]any{}), ShouldNotBeNil)
			dst := map[string]any{}
			So(mergeConfig(&dst, "bad"), ShouldNotBeNil)
		})

		Convey("should reject non-map upstream values", func() {
			dst := map[string]any{
				"upstream": map[string]any{
					"configs": []any{map[string]any{"name": "existing"}},
				},
			}
			So(mergeConfig(&dst, map[string]any{"upstream": []any{}}), ShouldNotBeNil)
			So(mergeConfig(&dst, map[string]any{"upstream": "bad"}), ShouldNotBeNil)
			So(dst["upstream"], ShouldHaveSameTypeAs, map[string]any{})
		})

		Convey("should deep-merge non-upstream maps and replace upstream wholesale", func() {
			dst := map[string]any{
				"server": map[string]any{
					"http": map[string]any{"addr": ":8000"},
				},
				"upstream": map[string]any{
					"configs": []any{map[string]any{"name": "old"}},
					"aliases": []any{map[string]any{"id": "a"}},
				},
			}
			src := map[any]any{
				"server": map[any]any{
					"grpc": map[any]any{"addr": []byte(":9000")},
				},
				"upstream": map[any]any{
					"configs": []any{map[any]any{"name": "new"}},
				},
			}

			So(mergeConfig(&dst, src), ShouldBeNil)
			server := dst["server"].(map[string]any)
			So(server["http"].(map[string]any)["addr"], ShouldEqual, ":8000")
			So(server["grpc"].(map[string]any)["addr"], ShouldEqual, ":9000")

			upstream := dst["upstream"].(map[string]any)
			So(upstream["aliases"], ShouldBeNil)
			So(len(upstream["configs"].([]any)), ShouldEqual, 1)
		})
	})
}
