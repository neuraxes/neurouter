package chat

import (
	"context"
	"iter"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/observability"
	"github.com/neuraxes/neurouter/internal/biz/repository"
)

type fixedElector struct{ model Model }

func (e fixedElector) ElectForChat(context.Context, *v1.ChatRequest) (Model, error) {
	return e.model, nil
}

type recordingModel struct {
	repo     repository.ChatRepo
	recorded []*v1.Statistics
	closed   bool
}

func (m *recordingModel) GenAITarget() observability.GenAITarget {
	return observability.GenAITarget{}
}

func (m *recordingModel) ChatRepo() repository.ChatRepo { return m.repo }

func (m *recordingModel) RecordUsage(_ context.Context, stats *v1.Statistics) {
	if !m.closed {
		m.recorded = append(m.recorded, stats)
	}
}

func (m *recordingModel) Close() { m.closed = true }

type streamRepo struct {
	repository.ChatRepo
	events []*v1.ChatEvent
	err    error
}

func (r *streamRepo) ChatStream(context.Context, *v1.ChatRequest) iter.Seq2[*v1.ChatEvent, error] {
	return func(yield func(*v1.ChatEvent, error) bool) {
		for _, event := range r.events {
			if !yield(event, nil) {
				return
			}
		}
		if r.err != nil {
			yield(nil, r.err)
		}
	}
}

type sendFunc func(*v1.ChatEvent) error

func (send sendFunc) Send(event *v1.ChatEvent) error { return send(event) }
