package model

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/biz/repository"
	"github.com/neuraxes/neurouter/internal/conf"
)

func TestNewModelUseCase(t *testing.T) {
	Convey("Test NewModelUseCase", t, func() {
		// Factories that return mock repos
		openAIFactory := func(*conf.OpenAIConfig) (repository.Repo, error) {
			return &mockChatEmbeddingRepo{}, nil
		}
		anthropicFactory := func(*conf.AnthropicConfig) (repository.Repo, error) {
			return &mockChatRepo{}, nil
		}
		googleFactory := func(*conf.GoogleConfig) (repository.Repo, error) {
			return &mockChatRepo{}, nil
		}
		neurouterFactory := func(*conf.NeurouterConfig) (repository.Repo, error) {
			return &mockChatRepo{}, nil
		}

		limiterFactory := &fakeLimiterFactory{}

		Convey("with nil config should return empty use case", func() {
			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			So(uc, ShouldNotBeNil)
			s := uc.currentSnapshot()
			So(s.models, ShouldBeEmpty)
			So(s.aliases, ShouldBeEmpty)
		})

		Convey("with empty configs should return empty use case", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{},
			}
			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			So(uc, ShouldNotBeNil)
			s := uc.currentSnapshot()
			So(s.models, ShouldBeEmpty)
			So(s.aliases, ShouldBeEmpty)
		})

		Convey("with OpenAI config should create models", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "openai",
						Models: []*conf.Model{
							{
								Id:           "gpt-4",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
							},
							{
								Id:           "text-embedding-ada",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_EMBEDDING},
							},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			s := uc.currentSnapshot()
			So(len(s.models), ShouldEqual, 2)
			So(s.models[0].config.Id, ShouldEqual, "gpt-4")
			So(s.models[1].config.Id, ShouldEqual, "text-embedding-ada")

			// ChatRepo should be set for both (since mockChatEmbeddingRepo implements both)
			So(s.models[0].chatRepo, ShouldNotBeNil)
			So(s.models[0].embeddingRepo, ShouldNotBeNil)
			So(s.models[1].chatRepo, ShouldNotBeNil)
			So(s.models[1].embeddingRepo, ShouldNotBeNil)
		})

		Convey("with Anthropic config should create models", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "anthropic",
						Models: []*conf.Model{
							{
								Id:           "claude-3",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
							},
						},
						Config: &conf.UpstreamConfig_Anthropic{
							Anthropic: &conf.AnthropicConfig{},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			s := uc.currentSnapshot()
			So(len(s.models), ShouldEqual, 1)
			So(s.models[0].config.Id, ShouldEqual, "claude-3")
			So(s.models[0].chatRepo, ShouldNotBeNil)
			// Anthropic factory returns mockChatRepo (not embedding-capable)
			So(s.models[0].embeddingRepo, ShouldBeNil)
		})

		Convey("with scheduling should create limiter groups", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "openai",
						Scheduling: &conf.UpstreamScheduling{
							ConcurrencyLimit: 10,
							RpmLimit:         100,
						},
						Models: []*conf.Model{
							{
								Id:           "gpt-4",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
								Scheduling: &conf.ModelScheduling{
									TpmLimit: 50000,
								},
							},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			s := uc.currentSnapshot()
			So(len(s.models), ShouldEqual, 1)
			// Upstream limiters should have concurrency + rpm
			So(len(s.models[0].upstreamLimiters.requestLimiters), ShouldEqual, 2)
			// Model limiters should have tpm
			So(len(s.models[0].modelLimiters.tokenLimiters), ShouldEqual, 1)
		})

		Convey("models in same upstream should share upstream limiters", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "openai",
						Scheduling: &conf.UpstreamScheduling{
							ConcurrencyLimit: 5,
						},
						Models: []*conf.Model{
							{Id: "model-a", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
							{Id: "model-b", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			s := uc.currentSnapshot()
			So(len(s.models), ShouldEqual, 2)
			// Both models should share the same upstream limiter group pointer
			So(s.models[0].upstreamLimiters, ShouldPointTo, s.models[1].upstreamLimiters)
		})

		Convey("with factory error should skip that upstream", func() {
			failFactory := func(*conf.OpenAIConfig) (repository.Repo, error) {
				return nil, errors.New("factory error")
			}

			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "failing",
						Models: []*conf.Model{
							{Id: "model", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				failFactory,
				slog.Default(),
			)
			defer cleanup()
			So(uc.currentSnapshot().models, ShouldBeEmpty)
		})

		Convey("with missing provider config should skip that upstream", func() {
			c := &conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "missing-provider",
						Models: []*conf.Model{
							{Id: "model", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
						},
					},
				},
			}

			uc, cleanup := NewModelUseCase(
				&mockKratosConfig{upstream: c},
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()
			So(uc.currentSnapshot().models, ShouldBeEmpty)
		})
	})
}

func TestModelUseCase_HotReload(t *testing.T) {
	Convey("Test ModelUseCase hot reload", t, func() {
		var openAICalls atomic.Int32
		var createdRepos []*closableMockRepo
		var reposMu sync.Mutex

		openAIFactory := func(*conf.OpenAIConfig) (repository.Repo, error) {
			openAICalls.Add(1)
			r := &closableMockRepo{}
			reposMu.Lock()
			createdRepos = append(createdRepos, r)
			reposMu.Unlock()
			return r, nil
		}
		anthropicFactory := func(*conf.AnthropicConfig) (repository.Repo, error) {
			return &mockChatRepo{}, nil
		}
		googleFactory := func(*conf.GoogleConfig) (repository.Repo, error) {
			return &mockChatRepo{}, nil
		}
		neurouterFactory := func(*conf.NeurouterConfig) (repository.Repo, error) {
			r := &closableMockRepo{}
			reposMu.Lock()
			createdRepos = append(createdRepos, r)
			reposMu.Unlock()
			return r, nil
		}
		limiterFactory := &fakeLimiterFactory{}

		Convey("should load upstreams when config is added after empty startup", func() {
			cfg := &mockKratosConfig{}
			uc, cleanup := NewModelUseCase(
				cfg,
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()

			models, err := uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(models, ShouldBeEmpty)

			_, err = uc.ElectForChat(context.Background(), &v1.ChatRequest{Model: "gpt-4"})
			So(errors.Is(err, entity.ErrNoUpstream), ShouldBeTrue)

			cfg.update(&conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "openai",
						Models: []*conf.Model{
							{Id: "gpt-4", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{ApiKey: "k1"},
						},
					},
				},
				Aliases: []*conf.AliasConfig{
					{
						Id:     "default",
						Actual: &conf.AliasConfig_ActualConfig{Upstream: "openai", Model: "gpt-4"},
					},
				},
			})

			models, err = uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(len(models), ShouldEqual, 2)

			elected, err := uc.ElectForChat(context.Background(), &v1.ChatRequest{Model: "default"})
			So(err, ShouldBeNil)
			elected.Close()
		})

		Convey("should keep existing upstreams when updated config fails to parse", func() {
			cfg := &mockKratosConfig{
				upstream: &conf.Upstream{
					Configs: []*conf.UpstreamConfig{
						{
							Name: "openai",
							Models: []*conf.Model{
								{Id: "gpt-4", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
							},
							Config: &conf.UpstreamConfig_OpenAi{
								OpenAi: &conf.OpenAIConfig{ApiKey: "k1"},
							},
						},
					},
				},
			}
			uc, cleanup := NewModelUseCase(
				cfg,
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()

			cfg.triggerError(errors.New("invalid proto"))

			models, err := uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(len(models), ShouldEqual, 1)
			So(models[0].Id, ShouldEqual, "gpt-4")
			So(openAICalls.Load(), ShouldEqual, 1)
		})

		Convey("should reuse unchanged repos and limiters across reloads", func() {
			cfg := &mockKratosConfig{
				upstream: &conf.Upstream{
					Configs: []*conf.UpstreamConfig{
						{
							Name:       "openai",
							Scheduling: &conf.UpstreamScheduling{ConcurrencyLimit: 5},
							Models: []*conf.Model{
								{
									Id:           "gpt-4",
									Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
									Scheduling:   &conf.ModelScheduling{TpmLimit: 1000},
								},
							},
							Config: &conf.UpstreamConfig_OpenAi{
								OpenAi: &conf.OpenAIConfig{ApiKey: "k1"},
							},
						},
					},
				},
			}
			uc, cleanup := NewModelUseCase(
				cfg,
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()

			s0 := uc.currentSnapshot()
			oldRepo := createdRepos[0]
			oldUpstreamLimiters := s0.models[0].upstreamLimiters
			oldModelLimiters := s0.models[0].modelLimiters

			// Add a new model without changing provider config or existing scheduling.
			cfg.update(&conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name:       "openai",
						Scheduling: &conf.UpstreamScheduling{ConcurrencyLimit: 5},
						Models: []*conf.Model{
							{
								Id:           "gpt-4",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
								Scheduling:   &conf.ModelScheduling{TpmLimit: 1000},
							},
							{
								Id:           "gpt-4o",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
							},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{ApiKey: "k1"},
						},
					},
				},
			})

			So(openAICalls.Load(), ShouldEqual, 1)
			So(oldRepo.closed.Load(), ShouldEqual, 0)
			s1 := uc.currentSnapshot()
			So(len(s1.models), ShouldEqual, 2)
			So(s1.models[0].upstreamLimiters, ShouldPointTo, oldUpstreamLimiters)
			So(s1.models[0].modelLimiters, ShouldPointTo, oldModelLimiters)

			// Change scheduling only: repo is still reused, limiters are rebuilt.
			cfg.update(&conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name:       "openai",
						Scheduling: &conf.UpstreamScheduling{ConcurrencyLimit: 10},
						Models: []*conf.Model{
							{
								Id:           "gpt-4",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
								Scheduling:   &conf.ModelScheduling{TpmLimit: 2000},
							},
						},
						Config: &conf.UpstreamConfig_OpenAi{
							OpenAi: &conf.OpenAIConfig{ApiKey: "k1"},
						},
					},
				},
			})

			So(openAICalls.Load(), ShouldEqual, 1)
			So(oldRepo.closed.Load(), ShouldEqual, 0)
			s2 := uc.currentSnapshot()
			So(s2.models[0].upstreamLimiters, ShouldNotPointTo, oldUpstreamLimiters)
			So(s2.models[0].modelLimiters, ShouldNotPointTo, oldModelLimiters)
		})

		Convey("should defer closing retired repos until in-flight requests complete", func() {
			cfg := &mockKratosConfig{
				upstream: &conf.Upstream{
					Configs: []*conf.UpstreamConfig{
						{
							Name: "downstream",
							Models: []*conf.Model{
								{
									Id: "model-a",
									Capabilities: []conf.Capability{
										conf.Capability_CAPABILITY_CHAT,
										conf.Capability_CAPABILITY_EMBEDDING,
									},
								},
							},
							Config: &conf.UpstreamConfig_Neurouter{
								Neurouter: &conf.NeurouterConfig{Endpoint: "127.0.0.1:9001"},
							},
						},
					},
				},
			}
			uc, cleanup := NewModelUseCase(
				cfg,
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)

			firstRepo := createdRepos[0]

			inFlightChat, err := uc.ElectForChat(context.Background(), &v1.ChatRequest{Model: "model-a"})
			So(err, ShouldBeNil)
			inFlightEmbed, err := uc.ElectForEmbedding(context.Background(), &v1.EmbedRequest{Model: "model-a"})
			So(err, ShouldBeNil)

			// Update endpoint so a new repo is created and the old one is retired.
			cfg.update(&conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "downstream",
						Models: []*conf.Model{
							{
								Id:           "model-a",
								Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
							},
						},
						Config: &conf.UpstreamConfig_Neurouter{
							Neurouter: &conf.NeurouterConfig{Endpoint: "127.0.0.1:9002"},
						},
					},
				},
			})

			secondRepo := createdRepos[1]
			So(firstRepo.closed.Load(), ShouldEqual, 0)
			So(secondRepo.closed.Load(), ShouldEqual, 0)

			// Closing one of two in-flight requests must not close the retired repo yet.
			inFlightChat.Close()
			inFlightChat.Close() // Idempotent close must not double-decrement refs.
			So(firstRepo.closed.Load(), ShouldEqual, 0)

			// Closing the last in-flight request triggers Close on the retired repo.
			inFlightEmbed.Close()
			So(firstRepo.closed.Load(), ShouldEqual, 1)
			So(secondRepo.closed.Load(), ShouldEqual, 0)

			// Shutdown cleanup closes remaining active repos and ignores further reloads.
			cleanup()
			So(secondRepo.closed.Load(), ShouldEqual, 1)

			cfg.update(&conf.Upstream{
				Configs: []*conf.UpstreamConfig{
					{
						Name: "downstream",
						Models: []*conf.Model{
							{Id: "model-a", Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT}},
						},
						Config: &conf.UpstreamConfig_Neurouter{
							Neurouter: &conf.NeurouterConfig{Endpoint: "127.0.0.1:9003"},
						},
					},
				},
			})
			So(len(createdRepos), ShouldEqual, 2)
		})

		Convey("should handle concurrent reads and reloads without races", func() {
			cfg := &mockKratosConfig{
				upstream: &conf.Upstream{
					Configs: []*conf.UpstreamConfig{
						{
							Name: "openai",
							Models: []*conf.Model{
								{
									Id: "gpt-4",
									Capabilities: []conf.Capability{
										conf.Capability_CAPABILITY_CHAT,
										conf.Capability_CAPABILITY_EMBEDDING,
									},
								},
							},
							Config: &conf.UpstreamConfig_OpenAi{
								OpenAi: &conf.OpenAIConfig{ApiKey: "k0"},
							},
						},
					},
				},
			}
			uc, cleanup := NewModelUseCase(
				cfg,
				limiterFactory,
				anthropicFactory,
				googleFactory,
				neurouterFactory,
				openAIFactory,
				slog.Default(),
			)
			defer cleanup()

			var wg sync.WaitGroup
			for range 4 {
				wg.Go(func() {
					for range 100 {
						_, _ = uc.ListAvailableModels(context.Background())
						if m, err := uc.ElectForChat(
							context.Background(),
							&v1.ChatRequest{Model: "gpt-4"},
						); err == nil {
							m.Close()
						}
						if m, err := uc.ElectForEmbedding(
							context.Background(),
							&v1.EmbedRequest{Model: "gpt-4"},
						); err == nil {
							m.Close()
						}
					}
				})
			}

			wg.Go(func() {
				for i := range 30 {
					key := "k0"
					if i%2 == 1 {
						key = "k1"
					}
					cfg.update(&conf.Upstream{
						Configs: []*conf.UpstreamConfig{
							{
								Name: "openai",
								Models: []*conf.Model{
									{
										Id: "gpt-4",
										Capabilities: []conf.Capability{
											conf.Capability_CAPABILITY_CHAT,
											conf.Capability_CAPABILITY_EMBEDDING,
										},
									},
								},
								Config: &conf.UpstreamConfig_OpenAi{
									OpenAi: &conf.OpenAIConfig{ApiKey: key},
								},
							},
						},
					})
				}
			})

			wg.Wait()
		})
	})
}

func TestListAvailableModels(t *testing.T) {
	Convey("Test ListAvailableModels", t, func() {
		Convey("with no models should return empty list", func() {
			uc := newTestUseCase(nil, nil)
			models, err := uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(models, ShouldBeEmpty)
		})

		Convey("should return all models with correct fields", func() {
			uc := newTestUseCase([]*model{
				{
					config: &conf.Model{
						Id:       "gpt-4",
						Name:     "GPT-4",
						Owner:    "openai",
						Provider: "openai",
						Modalities: []conf.Modality{
							conf.Modality_MODALITY_TEXT,
							conf.Modality_MODALITY_IMAGE,
						},
						Capabilities: []conf.Capability{
							conf.Capability_CAPABILITY_CHAT,
						},
					},
				},
				{
					config: &conf.Model{
						Id:       "text-embedding-ada",
						Name:     "Text Embedding Ada",
						Owner:    "openai",
						Provider: "openai",
						Modalities: []conf.Modality{
							conf.Modality_MODALITY_TEXT,
						},
						Capabilities: []conf.Capability{
							conf.Capability_CAPABILITY_EMBEDDING,
						},
					},
				},
			}, nil)

			models, err := uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(len(models), ShouldEqual, 2)

			So(models[0].Id, ShouldEqual, "gpt-4")
			So(models[0].Name, ShouldEqual, "GPT-4")
			So(models[0].Owner, ShouldEqual, "openai")
			So(models[0].Provider, ShouldEqual, "openai")
			So(
				models[0].Modalities,
				ShouldResemble,
				[]v1.Modality{v1.Modality_MODALITY_TEXT, v1.Modality_MODALITY_IMAGE},
			)
			So(models[0].Capabilities, ShouldResemble, []v1.Capability{v1.Capability_CAPABILITY_CHAT})

			So(models[1].Id, ShouldEqual, "text-embedding-ada")
			So(models[1].Name, ShouldEqual, "Text Embedding Ada")
			So(models[1].Owner, ShouldEqual, "openai")
			So(models[1].Provider, ShouldEqual, "openai")
			So(models[1].Modalities, ShouldResemble, []v1.Modality{v1.Modality_MODALITY_TEXT})
			So(models[1].Capabilities, ShouldResemble, []v1.Capability{v1.Capability_CAPABILITY_EMBEDDING})
		})

		Convey("should list an alias with its own ID and name and the target's capabilities", func() {
			target := &model{config: &conf.Model{
				Id:           "gpt-4",
				Name:         "GPT-4",
				Capabilities: []conf.Capability{conf.Capability_CAPABILITY_CHAT},
			}}
			uc := newTestUseCase([]*model{target}, map[string]*alias{
				"default": {
					config: &conf.AliasConfig{Id: "default", Name: "Default Chat"},
					models: []*model{target},
				},
			})

			models, err := uc.ListAvailableModels(context.Background())
			So(err, ShouldBeNil)
			So(models, ShouldHaveLength, 2)
			So(models[0].Id, ShouldEqual, "gpt-4")
			So(models[0].Name, ShouldEqual, "GPT-4")
			So(models[1].Id, ShouldEqual, "default")
			So(models[1].Name, ShouldEqual, "Default Chat")
			So(models[1].Capabilities, ShouldResemble, []v1.Capability{v1.Capability_CAPABILITY_CHAT})
		})
	})
}
