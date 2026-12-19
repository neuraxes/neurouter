package chat

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
	"google.golang.org/protobuf/proto"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/observability"
)

func TestChatStreamUsage(t *testing.T) {
	Convey("Given a chat stream with reserved quota", t, func() {
		repo := &streamRepo{}
		model := &recordingModel{repo: repo}
		instrumenter, err := observability.NewGenAIInstrumenter(nil, nil)
		So(err, ShouldBeNil)
		uc := NewChatUseCase(fixedElector{model: model}, instrumenter, slog.Default())
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		req := &v1.ChatRequest{Model: "test"}

		Convey("An upstream failure before the first event releases the reservation", func() {
			repo.err = errors.New("upstream unavailable")
			err := uc.ChatStream(ctx, req, sendFunc(func(*v1.ChatEvent) error { return nil }))
			So(errors.Is(err, repo.err), ShouldBeTrue)
			So(model.recorded, ShouldBeEmpty)
			So(model.closed, ShouldBeTrue)
		})

		Convey("A failed first write without usage settles the estimated cost", func() {
			repo.events = []*v1.ChatEvent{newTestChatEvent(v1.NewMessageStartEvent("msg", "test"))}
			err := uc.ChatStream(ctx, req, sendFunc(func(*v1.ChatEvent) error { return io.ErrClosedPipe }))
			So(errors.Is(err, io.ErrClosedPipe), ShouldBeTrue)
			So(model.recorded, ShouldHaveLength, 1)
			So(model.recorded[0], ShouldBeNil)
			So(model.closed, ShouldBeTrue)
		})

		Convey("When the upstream reports usage across two events", func() {
			start := newTestChatEvent(v1.NewMessageStartEvent("msg", "test"))
			start.Usage = &v1.Usage{InputTokens: 100}
			stop := newTestChatEvent(v1.NewMessageStopEvent(v1.ChatStatus_CHAT_STATUS_COMPLETED))
			stop.Usage = &v1.Usage{OutputTokens: 10}
			repo.events = []*v1.ChatEvent{start, stop}

			Convey("A failed final write returns the error and settles all usage", func() {
				err := uc.ChatStream(ctx, req, sendFunc(func(event *v1.ChatEvent) error {
					if event.GetMessageStop() != nil {
						return io.ErrClosedPipe
					}
					return nil
				}))
				So(errors.Is(err, io.ErrClosedPipe), ShouldBeTrue)
			})

			Convey("Cancellation stops delivery and keeps usage received from the upstream", func() {
				sent := 0
				err := uc.ChatStream(ctx, req, sendFunc(func(*v1.ChatEvent) error {
					sent++
					cancel()
					return nil
				}))
				So(err, ShouldBeNil)
				So(sent, ShouldEqual, 1)
			})

			Convey("Successful delivery settles all usage", func() {
				err := uc.ChatStream(ctx, req, sendFunc(func(*v1.ChatEvent) error { return nil }))
				So(err, ShouldBeNil)
			})

			So(model.recorded, ShouldHaveLength, 1)
			So(proto.Equal(model.recorded[0].GetUsage(), &v1.Usage{InputTokens: 100, OutputTokens: 10}), ShouldBeTrue)
			So(model.closed, ShouldBeTrue)
		})
	})
}
