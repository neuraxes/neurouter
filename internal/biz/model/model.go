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

package model

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/go-kratos/kratos/v3/config"
	"google.golang.org/protobuf/proto"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/biz/repository"
	"github.com/neuraxes/neurouter/internal/conf"
)

type UseCase interface {
	ListAvailableModels(ctx context.Context) ([]*entity.ModelSpec, error)
}

type UseCaseImpl struct {
	mu       sync.RWMutex
	current  *routingSnapshot
	reloadMu sync.Mutex
	closed   bool

	factories upstreamFactories
	log       *slog.Logger
}

func NewModelUseCase(
	c config.Config,
	limiterFactory repository.LimiterFactory,
	anthropicFactory repository.UpstreamFactory[conf.AnthropicConfig],
	googleFactory repository.UpstreamFactory[conf.GoogleConfig],
	neurouterFactory repository.UpstreamFactory[conf.NeurouterConfig],
	openAIFactory repository.UpstreamFactory[conf.OpenAIConfig],
	logger *slog.Logger,
) (*UseCaseImpl, func()) {
	uc := &UseCaseImpl{
		current: newRoutingSnapshot(nil, nil, nil, nil),
		factories: upstreamFactories{
			limiter:   limiterFactory,
			anthropic: anthropicFactory,
			google:    googleFactory,
			neurouter: neurouterFactory,
			openAI:    openAIFactory,
		},
		log: logger,
	}

	// Register Watch before the initial load so updates emitted right after
	// c.Load() cannot slip between caching "upstream" and registering the observer.
	if err := c.Watch("upstream", func(_ string, v config.Value) {
		uc.reloadFromValue(v)
	}); err != nil {
		logger.Warn("failed to watch upstream config", "error", err)
	}

	uc.reloadFromConfig(c)

	return uc, uc.close
}

func (uc *UseCaseImpl) ListAvailableModels(_ context.Context) ([]*entity.ModelSpec, error) {
	s := uc.currentSnapshot()
	if s == nil {
		return nil, nil
	}

	var specs []*entity.ModelSpec

	for _, m := range s.models {
		specs = append(specs, convertModelConfigToSpec(m.config))
	}

	// Add virtual models from aliases
	for _, a := range s.aliases {
		actual := a.models[0]
		spec := convertModelConfigToSpec(actual.config)
		spec.Id = a.config.Id
		if a.config.Name != "" {
			spec.Name = a.config.Name
		}
		specs = append(specs, spec)
	}

	return specs, nil
}

type upstreamFactories struct {
	limiter   repository.LimiterFactory
	anthropic repository.UpstreamFactory[conf.AnthropicConfig]
	google    repository.UpstreamFactory[conf.GoogleConfig]
	neurouter repository.UpstreamFactory[conf.NeurouterConfig]
	openAI    repository.UpstreamFactory[conf.OpenAIConfig]
}

type model struct {
	config           *conf.Model
	upstreamConfig   *conf.UpstreamConfig
	chatRepo         repository.ChatRepo
	embeddingRepo    repository.EmbeddingRepo
	upstreamLimiters *limiterGroup // shared across models in same upstream
	modelLimiters    *limiterGroup // specific to this model
}

type alias struct {
	config *conf.AliasConfig
	models []*model
}

type repoHandle struct {
	name      string
	repo      repository.Repo
	owners    atomic.Int64
	closeOnce sync.Once
	log       *slog.Logger
}

func newRepoHandle(name string, repo repository.Repo, logger *slog.Logger) *repoHandle {
	h := &repoHandle{
		name: name,
		repo: repo,
		log:  logger,
	}
	h.owners.Store(1)
	return h
}

func (h *repoHandle) acquire() {
	h.owners.Add(1)
}

func (h *repoHandle) release() {
	if h.owners.Add(-1) != 0 {
		return
	}
	h.closeOnce.Do(func() {
		closer, ok := h.repo.(io.Closer)
		if !ok {
			return
		}
		if err := closer.Close(); err != nil && h.log != nil {
			h.log.Error("failed to close upstream repository", "error", err, "upstream", h.name)
		}
	})
}

type modelLimiterEntry struct {
	scheduling *conf.ModelScheduling
	limiters   *limiterGroup
}

type upstreamEntry struct {
	config        *conf.UpstreamConfig
	repo          *repoHandle
	limiters      *limiterGroup
	modelLimiters map[string]*modelLimiterEntry
}

// routingSnapshot is an immutable routing table whose lifetime is reference-counted.
// In-flight requests hold a reference until their elected model closes, so retired
// upstream connections are closed only after all active requests using them finish.
type routingSnapshot struct {
	models  []*model
	aliases map[string]*alias
	entries []*upstreamEntry
	byName  map[string]*upstreamEntry

	refs atomic.Int64
}

func newRoutingSnapshot(
	models []*model,
	aliases map[string]*alias,
	entries []*upstreamEntry,
	byName map[string]*upstreamEntry,
) *routingSnapshot {
	s := &routingSnapshot{
		models:  models,
		aliases: aliases,
		entries: entries,
		byName:  byName,
	}
	s.refs.Store(1)
	return s
}

func (s *routingSnapshot) release() {
	if s == nil {
		return
	}
	if s.refs.Add(-1) != 0 {
		return
	}
	for _, entry := range s.entries {
		entry.repo.release()
	}
}

func (uc *UseCaseImpl) reloadFromConfig(c config.Config) {
	uc.reloadMu.Lock()
	defer uc.reloadMu.Unlock()

	if uc.closed {
		return
	}

	v := c.Value("upstream")
	if v.Load() == nil {
		return
	}

	uc.reloadFromValueLocked(v)
}

func (uc *UseCaseImpl) reloadFromValue(v config.Value) {
	uc.reloadMu.Lock()
	defer uc.reloadMu.Unlock()

	if uc.closed {
		return
	}

	uc.reloadFromValueLocked(v)
}

// reloadFromValueLocked scans inside reloadMu so concurrent watch callbacks from
// multiple sources always read the latest cached config value in serialization order.
func (uc *UseCaseImpl) reloadFromValueLocked(v config.Value) {
	var next conf.Upstream
	if err := v.Scan(&next); err != nil {
		if !errors.Is(err, config.ErrNotFound) {
			uc.log.Error("failed to parse upstream config", "error", err)
		}
		return
	}

	uc.reloadLocked(&next)
}

func (uc *UseCaseImpl) reloadLocked(upstream *conf.Upstream) {
	next := uc.buildSnapshot(uc.current, upstream)

	uc.mu.Lock()
	old := uc.current
	uc.current = next
	uc.mu.Unlock()

	old.release()

	uc.log.Info(
		"loaded upstream config",
		"upstreams", len(next.entries),
		"models", len(next.models),
		"aliases", len(next.aliases),
	)
}

func (uc *UseCaseImpl) buildSnapshot(prev *routingSnapshot, upstream *conf.Upstream) *routingSnapshot {
	if upstream == nil {
		return newRoutingSnapshot(nil, nil, nil, nil)
	}

	var (
		models          []*model
		entries         []*upstreamEntry
		byName          = make(map[string]*upstreamEntry, len(upstream.Configs))
		reusedUpstreams = make(map[string]struct{})
	)

	for _, upstreamConfig := range upstream.Configs {
		var prevEntry *upstreamEntry
		if prev != nil && upstreamConfig.Name != "" {
			if _, reused := reusedUpstreams[upstreamConfig.Name]; !reused {
				if candidate := prev.byName[upstreamConfig.Name]; candidate != nil {
					prevEntry = candidate
					reusedUpstreams[upstreamConfig.Name] = struct{}{}
				}
			}
		}

		entry, upstreamModels, ok := uc.buildUpstreamEntry(prevEntry, upstreamConfig)
		if !ok {
			continue
		}

		entries = append(entries, entry)
		if upstreamConfig.Name != "" {
			if _, exists := byName[upstreamConfig.Name]; !exists {
				byName[upstreamConfig.Name] = entry
			}
		}
		models = append(models, upstreamModels...)
	}

	aliases := uc.buildAliases(upstream.GetAliases(), models)
	return newRoutingSnapshot(models, aliases, entries, byName)
}

func (uc *UseCaseImpl) buildUpstreamEntry(
	prev *upstreamEntry,
	upstreamConfig *conf.UpstreamConfig,
) (*upstreamEntry, []*model, bool) {
	var handle *repoHandle
	if prev != nil && sameProviderConfig(prev.config, upstreamConfig) {
		prev.repo.acquire()
		handle = prev.repo
	} else {
		repo, err := uc.createRepo(upstreamConfig)
		if err != nil {
			uc.log.Error("failed to create upstream repository", "error", err, "upstream", upstreamConfig.Name)
			return nil, nil, false
		}
		handle = newRepoHandle(upstreamConfig.Name, repo, uc.log)
	}

	// Reuse upstream limiters when scheduling is unchanged so live concurrency,
	// token buckets, and daily quotas survive unrelated config reloads.
	var upstreamLimiters *limiterGroup
	if prev != nil && sameUpstreamScheduling(prev.config.GetScheduling(), upstreamConfig.GetScheduling()) {
		upstreamLimiters = prev.limiters
	} else {
		us := upstreamConfig.GetScheduling()
		upstreamLimiters = newLimiterGroup(
			uc.factories.limiter,
			us.GetConcurrencyLimit(),
			us.GetRpmLimit(),
			us.GetRpdLimit(),
			us.GetTpmLimit(),
			us.GetTpdLimit(),
		)
	}

	chatRepo, _ := handle.repo.(repository.ChatRepo)
	embeddingRepo, _ := handle.repo.(repository.EmbeddingRepo)

	modelConfigs := upstreamConfig.GetModels()
	models := make([]*model, 0, len(modelConfigs))
	modelLimitersByID := make(map[string]*modelLimiterEntry, len(modelConfigs))
	reusedModels := make(map[string]struct{}, len(modelConfigs))

	for _, modelConfig := range modelConfigs {
		var modelLimiters *limiterGroup
		if prev != nil && modelConfig.Id != "" {
			if _, reused := reusedModels[modelConfig.Id]; !reused {
				if prevModel := prev.modelLimiters[modelConfig.Id]; prevModel != nil &&
					sameModelScheduling(prevModel.scheduling, modelConfig.GetScheduling()) {
					modelLimiters = prevModel.limiters
					reusedModels[modelConfig.Id] = struct{}{}
				}
			}
		}
		if modelLimiters == nil {
			ms := modelConfig.GetScheduling()
			modelLimiters = newLimiterGroup(
				uc.factories.limiter,
				ms.GetConcurrencyLimit(),
				ms.GetRpmLimit(),
				ms.GetRpdLimit(),
				ms.GetTpmLimit(),
				ms.GetTpdLimit(),
			)
		}

		if modelConfig.Id != "" {
			if _, exists := modelLimitersByID[modelConfig.Id]; !exists {
				modelLimitersByID[modelConfig.Id] = &modelLimiterEntry{
					scheduling: modelConfig.GetScheduling(),
					limiters:   modelLimiters,
				}
			}
		}

		models = append(models, &model{
			config:           modelConfig,
			upstreamConfig:   upstreamConfig,
			chatRepo:         chatRepo,
			embeddingRepo:    embeddingRepo,
			upstreamLimiters: upstreamLimiters,
			modelLimiters:    modelLimiters,
		})
	}

	entry := &upstreamEntry{
		config:        upstreamConfig,
		repo:          handle,
		limiters:      upstreamLimiters,
		modelLimiters: modelLimitersByID,
	}
	return entry, models, true
}

func (uc *UseCaseImpl) createRepo(upstreamConfig *conf.UpstreamConfig) (repository.Repo, error) {
	switch upstreamConfig.GetConfig().(type) {
	case *conf.UpstreamConfig_Neurouter:
		return uc.factories.neurouter(upstreamConfig.GetNeurouter())
	case *conf.UpstreamConfig_OpenAi:
		return uc.factories.openAI(upstreamConfig.GetOpenAi())
	case *conf.UpstreamConfig_Google:
		return uc.factories.google(upstreamConfig.GetGoogle())
	case *conf.UpstreamConfig_Anthropic:
		return uc.factories.anthropic(upstreamConfig.GetAnthropic())
	default:
		return nil, errors.New("missing upstream provider config")
	}
}

func (uc *UseCaseImpl) buildAliases(aliasConfigs []*conf.AliasConfig, models []*model) map[string]*alias {
	aliases := make(map[string]*alias, len(aliasConfigs))
	for _, ac := range aliasConfigs {
		actual := ac.GetActual()
		if actual == nil {
			uc.log.Error("alias is missing actual config", "alias", ac.GetId())
			continue
		}
		var resolved []*model
		for _, m := range models {
			if m.config.Id != actual.GetModel() {
				continue
			}
			if upstreamName := actual.GetUpstream(); upstreamName != "" && m.upstreamConfig.Name != upstreamName {
				continue
			}
			resolved = append(resolved, m)
		}
		if len(resolved) == 0 {
			uc.log.Error(
				"alias target model not found",
				"alias", ac.GetId(),
				"upstream", actual.GetUpstream(),
				"model", actual.GetModel(),
			)
			continue
		}
		aliases[ac.GetId()] = &alias{config: ac, models: resolved}
	}
	return aliases
}

// acquireSnapshot reads the current snapshot and increments its reference count
// under the read lock so reload cannot drop the final reference and close retired
// repositories before an in-flight election finishes acquiring its reference.
func (uc *UseCaseImpl) acquireSnapshot() *routingSnapshot {
	uc.mu.RLock()
	s := uc.current
	if s != nil {
		s.refs.Add(1)
	}
	uc.mu.RUnlock()
	return s
}

func (uc *UseCaseImpl) currentSnapshot() *routingSnapshot {
	uc.mu.RLock()
	s := uc.current
	uc.mu.RUnlock()
	return s
}

func (uc *UseCaseImpl) close() {
	uc.reloadMu.Lock()
	defer uc.reloadMu.Unlock()

	if uc.closed {
		return
	}
	uc.closed = true

	uc.mu.Lock()
	old := uc.current
	uc.current = nil
	uc.mu.Unlock()

	old.release()
}

func sameProviderConfig(a, b *conf.UpstreamConfig) bool {
	if a == nil || b == nil {
		return false
	}
	switch ac := a.GetConfig().(type) {
	case *conf.UpstreamConfig_Neurouter:
		bc, ok := b.GetConfig().(*conf.UpstreamConfig_Neurouter)
		return ok && proto.Equal(ac.Neurouter, bc.Neurouter)
	case *conf.UpstreamConfig_OpenAi:
		bc, ok := b.GetConfig().(*conf.UpstreamConfig_OpenAi)
		return ok && proto.Equal(ac.OpenAi, bc.OpenAi)
	case *conf.UpstreamConfig_Google:
		bc, ok := b.GetConfig().(*conf.UpstreamConfig_Google)
		return ok && proto.Equal(ac.Google, bc.Google)
	case *conf.UpstreamConfig_Anthropic:
		bc, ok := b.GetConfig().(*conf.UpstreamConfig_Anthropic)
		return ok && proto.Equal(ac.Anthropic, bc.Anthropic)
	default:
		return false
	}
}

func sameUpstreamScheduling(a, b *conf.UpstreamScheduling) bool {
	if a == nil {
		a = &conf.UpstreamScheduling{}
	}
	if b == nil {
		b = &conf.UpstreamScheduling{}
	}
	return proto.Equal(a, b)
}

func sameModelScheduling(a, b *conf.ModelScheduling) bool {
	if a == nil {
		a = &conf.ModelScheduling{}
	}
	if b == nil {
		b = &conf.ModelScheduling{}
	}
	return proto.Equal(a, b)
}

func convertModelConfigToSpec(cfg *conf.Model) *entity.ModelSpec {
	modalities := make([]v1.Modality, 0, len(cfg.Modalities))
	for _, modality := range cfg.Modalities {
		modalities = append(modalities, v1.Modality(modality))
	}
	capabilities := make([]v1.Capability, 0, len(cfg.Capabilities))
	for _, capability := range cfg.Capabilities {
		capabilities = append(capabilities, v1.Capability(capability))
	}
	return &entity.ModelSpec{
		Id:            cfg.Id,
		Name:          cfg.Name,
		Owner:         cfg.Owner,
		Provider:      cfg.Provider,
		Modalities:    modalities,
		Capabilities:  capabilities,
		ContextLength: cfg.ContextLength,
	}
}
