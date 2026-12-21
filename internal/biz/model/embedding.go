package model

import (
	"context"
	"slices"
	"sync"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/embedding"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/biz/repository"
	"github.com/neuraxes/neurouter/internal/conf"
)

type embeddingModel struct {
	*model
	snapshot        *routingSnapshot
	releaseOnce     sync.Once
	reservations    *reservationSet
	estimatedTokens int64
}

func (m *embeddingModel) EmbeddingRepo() repository.EmbeddingRepo { return m.embeddingRepo }

func (m *embeddingModel) RecordUsage(_ context.Context, actualTokens int64) {
	// If upstream doesn't provide usage info, fall back to estimated tokens
	if actualTokens == 0 {
		actualTokens = m.estimatedTokens
	}

	// Complete reservations with actual token usage
	m.reservations.complete(actualTokens)
}

func (m *embeddingModel) Close() {
	m.reservations.cancel()
	m.releaseOnce.Do(func() {
		m.snapshot.release()
	})
}

// estimateEmbeddingTokens provides a rough token estimate for an embedding request.
// Uses ~4 characters per token heuristic.
func estimateEmbeddingTokens(req *v1.EmbedRequest) int64 {
	totalChars := 0
	for _, c := range req.Contents {
		totalChars += len(c.GetText().GetText())
	}
	if totalChars == 0 {
		return 0
	}
	return int64(totalChars/4) + 1
}

func (uc *UseCaseImpl) ElectForEmbedding(ctx context.Context, req *v1.EmbedRequest) (embedding.Model, error) {
	s := uc.acquireSnapshot()
	if s == nil {
		return nil, entity.ErrNoUpstream
	}
	handedOff := false
	defer func() {
		if !handedOff {
			s.release()
		}
	}()

	estimatedTokens := estimateEmbeddingTokens(req) // Estimate input tokens roughly: ~4 chars per token

	// Collect all available candidates
	var allCandidates []*model
	var matchingCandidates []*model

	for _, m := range s.models {
		if m.embeddingRepo == nil || !slices.Contains(m.config.Capabilities, conf.Capability_CAPABILITY_EMBEDDING) {
			continue
		}
		allCandidates = append(allCandidates, m)
		if m.config.Id == req.Model {
			matchingCandidates = append(matchingCandidates, m)
		}
	}

	if a := s.aliases[req.Model]; a != nil {
		for _, m := range a.models {
			if m.embeddingRepo == nil || !slices.Contains(m.config.Capabilities, conf.Capability_CAPABILITY_EMBEDDING) {
				continue
			}
			if !slices.Contains(matchingCandidates, m) {
				matchingCandidates = append(matchingCandidates, m)
			}
		}
	}

	var selected *model
	var rs *reservationSet
	var err error

	// If there are matching models, randomly select from them
	switch {
	case len(matchingCandidates) > 0:
		selected, rs, err = electFromCandidates(ctx, matchingCandidates, estimatedTokens)
		if err != nil {
			return nil, err
		}
		uc.log.InfoContext(
			ctx,
			"selected model",
			"upstream", selected.upstreamConfig.Name,
			"model", selected.config.Id,
		)
	case len(allCandidates) > 0:
		// No matching models, randomly select from all candidates
		selected, rs, err = electFromCandidates(ctx, allCandidates, estimatedTokens)
		if err != nil {
			return nil, err
		}
		uc.log.InfoContext(
			ctx,
			"selected fallback model",
			"upstream", selected.upstreamConfig.Name,
			"model", selected.config.Id,
			"requested_model", req.Model,
		)
	default:
		return nil, entity.ErrNoUpstream
	}

	// Update request model to upstream ID
	if selected.config.UpstreamId != "" {
		req.Model = selected.config.UpstreamId
	} else {
		req.Model = selected.config.Id
	}

	handedOff = true
	return &embeddingModel{
		model:           selected,
		snapshot:        s,
		reservations:    rs,
		estimatedTokens: estimatedTokens,
	}, nil
}
