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
	"fmt"

	"github.com/go-kratos/kratos/v3/config"
	"github.com/go-kratos/kratos/v3/config/env"
)

const upstreamKey = "upstream"

// NewConfig creates a Kratos config seeded with an empty upstream object so
// Watch("upstream", ...) always succeeds even when no upstream config exists at
// startup, and subsequent updates from local or remote sources trigger reloads.
func NewConfig(sources ...config.Source) config.Config {
	allSources := make([]config.Source, 0, len(sources)+1)
	allSources = append(allSources, defaultUpstreamSource{})
	allSources = append(allSources, sources...)
	return config.New(
		config.WithSource(allSources...),
		config.WithMergeFunc(mergeConfig),
		config.WithResolveActualTypes(true),
	)
}

type defaultUpstreamSource struct{}

func (defaultUpstreamSource) Load() ([]*config.KeyValue, error) {
	return []*config.KeyValue{
		{
			Key:    "default_upstream",
			Format: "json",
			Value:  []byte(`{"upstream":{}}`),
		},
	}, nil
}

func (defaultUpstreamSource) Watch() (config.Watcher, error) {
	return env.NewWatcher()
}

// mergeConfig deep-merges top-level config maps like Kratos's default merge,
// except the top-level "upstream" key is replaced wholesale when present in src.
// Replacing "upstream" prevents deleted subkeys (such as aliases) from sticking
// around across reloads, and normalizing a nil value to an empty map preserves
// the map[string]any type Kratos requires to fire Watch observers.
//
// Constraint: all "upstream" settings must live in a single config file/source
// (splitting configs and aliases across files will overwrite the earlier one),
// and clearing all upstreams requires setting "upstream:" or "upstream: {}"
// rather than omitting the key.
func mergeConfig(dst, src any) error {
	dstMap, ok := dst.(*map[string]any)
	if !ok {
		return fmt.Errorf("conf: merge dst must be *map[string]any, got %T", dst)
	}
	srcMap, ok := convertMap(src).(map[string]any)
	if !ok {
		return fmt.Errorf("conf: merge src must be map[string]any, got %T", src)
	}
	if *dstMap == nil {
		*dstMap = make(map[string]any, len(srcMap))
	}
	for key, srcValue := range srcMap {
		if key == upstreamKey {
			switch v := srcValue.(type) {
			case nil:
				(*dstMap)[key] = map[string]any{}
			case map[string]any:
				(*dstMap)[key] = v
			default:
				return fmt.Errorf("conf: upstream must be map[string]any, got %T", srcValue)
			}
			continue
		}
		mergeEntry(*dstMap, key, srcValue)
	}
	return nil
}

func mergeEntry(dst map[string]any, key string, srcValue any) {
	if srcMap, ok := srcValue.(map[string]any); ok {
		if dstMap, ok := dst[key].(map[string]any); ok {
			mergeMap(dstMap, srcMap)
			return
		}
	}
	dst[key] = srcValue
}

func mergeMap(dst, src map[string]any) {
	for key, srcValue := range src {
		mergeEntry(dst, key, srcValue)
	}
}

func convertMap(src any) any {
	switch m := src.(type) {
	case map[string]any:
		dst := make(map[string]any, len(m))
		for k, v := range m {
			dst[k] = convertMap(v)
		}
		return dst
	case map[any]any:
		dst := make(map[string]any, len(m))
		for k, v := range m {
			dst[fmt.Sprint(k)] = convertMap(v)
		}
		return dst
	case []any:
		dst := make([]any, len(m))
		for k, v := range m {
			dst[k] = convertMap(v)
		}
		return dst
	case []byte:
		return string(m)
	default:
		return src
	}
}
