package model

import (
	"context"
	"iter"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-kratos/kratos/v3/config"
	"google.golang.org/protobuf/proto"

	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/biz/repository"
	"github.com/neuraxes/neurouter/internal/conf"
)

func newTestUseCase(models []*model, aliases map[string]*alias) *UseCaseImpl {
	return &UseCaseImpl{
		current: newRoutingSnapshot(models, aliases, nil, nil),
		log:     slog.Default(),
	}
}

type mockKratosConfig struct {
	mu       sync.Mutex
	upstream *conf.Upstream
	observer config.Observer
}

func (m *mockKratosConfig) Load() error    { return nil }
func (m *mockKratosConfig) Scan(any) error { return nil }
func (m *mockKratosConfig) Value(string) config.Value {
	m.mu.Lock()
	u := m.upstream
	m.mu.Unlock()
	return &mockConfigValue{upstream: u}
}

func (m *mockKratosConfig) Watch(_ string, o config.Observer) error {
	m.mu.Lock()
	m.observer = o
	m.mu.Unlock()
	return nil
}

func (m *mockKratosConfig) Close() error { return nil }

func (m *mockKratosConfig) update(u *conf.Upstream) {
	m.mu.Lock()
	m.upstream = u
	obs := m.observer
	m.mu.Unlock()
	if obs != nil {
		obs("upstream", &mockConfigValue{upstream: u})
	}
}

func (m *mockKratosConfig) triggerError(err error) {
	m.mu.Lock()
	obs := m.observer
	m.mu.Unlock()
	if obs != nil {
		obs("upstream", &mockConfigValue{scanErr: err})
	}
}

type mockConfigValue struct {
	upstream *conf.Upstream
	scanErr  error
}

func (v *mockConfigValue) Bool() (bool, error)                   { return false, nil }
func (v *mockConfigValue) Int() (int64, error)                   { return 0, nil }
func (v *mockConfigValue) Float() (float64, error)               { return 0, nil }
func (v *mockConfigValue) String() (string, error)               { return "", nil }
func (v *mockConfigValue) Duration() (time.Duration, error)      { return 0, nil }
func (v *mockConfigValue) Slice() ([]config.Value, error)        { return nil, nil }
func (v *mockConfigValue) Map() (map[string]config.Value, error) { return nil, nil }
func (v *mockConfigValue) Load() any {
	if v.upstream == nil && v.scanErr == nil {
		return nil
	}
	return v.upstream
}
func (v *mockConfigValue) Store(any) {}
func (v *mockConfigValue) Scan(dst any) error {
	if v.scanErr != nil {
		return v.scanErr
	}
	if v.upstream == nil {
		return config.ErrNotFound
	}
	proto.Merge(dst.(proto.Message), v.upstream)
	return nil
}

// mockChatRepo implements repository.ChatRepo for testing.
type mockChatRepo struct{}

func (m *mockChatRepo) Chat(context.Context, *entity.ChatRequest) (*entity.ChatResponse, error) {
	return nil, nil
}

func (m *mockChatRepo) ChatStream(context.Context, *entity.ChatRequest) iter.Seq2[*entity.ChatEvent, error] {
	return nil
}

var _ repository.ChatRepo = (*mockChatRepo)(nil)

type closableMockRepo struct {
	mockChatEmbeddingRepo
	closed atomic.Int32
}

func (r *closableMockRepo) Close() error {
	r.closed.Add(1)
	return nil
}

// mockEmbeddingRepo implements repository.EmbeddingRepo for testing.
type mockEmbeddingRepo struct{}

func (m *mockEmbeddingRepo) Embed(context.Context, *entity.EmbedRequest) (*entity.EmbedResponse, error) {
	return nil, nil
}

var _ repository.EmbeddingRepo = (*mockEmbeddingRepo)(nil)

// mockChatEmbeddingRepo implements both ChatRepo and EmbeddingRepo for testing.
type mockChatEmbeddingRepo struct {
	mockChatRepo
	mockEmbeddingRepo
}

type fakeLimiterFactory struct{}

func (f *fakeLimiterFactory) NewConcurrencyLimiter(limit int64) repository.RequestLimiter {
	return newFakeRequestLimiter(limit)
}

func (f *fakeLimiterFactory) NewRPMLimiter(limit int64) repository.RequestLimiter {
	return newFakeRequestLimiter(limit)
}

func (f *fakeLimiterFactory) NewDailyRequestLimiter(limit int64) repository.RequestLimiter {
	return newFakeRequestLimiter(limit)
}

func (f *fakeLimiterFactory) NewTPMLimiter(limit int64) repository.TokenLimiter {
	return newFakeTokenLimiter(limit)
}

func (f *fakeLimiterFactory) NewDailyTokenLimiter(limit int64) repository.TokenLimiter {
	return newFakeTokenLimiter(limit)
}

type fakeRequestLimiter struct {
	sem chan struct{}
}

func newFakeRequestLimiter(limit int64) repository.RequestLimiter {
	if limit <= 0 {
		return nil
	}
	return &fakeRequestLimiter{
		sem: make(chan struct{}, limit),
	}
}

func (l *fakeRequestLimiter) Probe() time.Duration {
	select {
	case l.sem <- struct{}{}:
		<-l.sem
		return 0
	default:
		return time.Second
	}
}

func (l *fakeRequestLimiter) Reserve() (repository.Reservation, error) {
	select {
	case l.sem <- struct{}{}:
		return &fakeRequestReservation{limiter: l, acquired: true}, nil
	default:
		return &fakeRequestReservation{limiter: l, acquired: false}, nil
	}
}

type fakeRequestReservation struct {
	limiter  *fakeRequestLimiter
	acquired bool
	released bool
}

func (r *fakeRequestReservation) Delay() time.Duration {
	if r.acquired {
		return 0
	}
	return time.Second
}

func (r *fakeRequestReservation) Wait(ctx context.Context) error {
	if r.acquired || r.released {
		return nil
	}
	select {
	case r.limiter.sem <- struct{}{}:
		r.acquired = true
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *fakeRequestReservation) Cancel() {
	if r.acquired && !r.released {
		<-r.limiter.sem
		r.released = true
	}
}

func (r *fakeRequestReservation) Complete() {
	r.Cancel()
}

type fakeTokenLimiter struct {
	mu    sync.Mutex
	limit int64
	used  int64
}

func newFakeTokenLimiter(limit int64) repository.TokenLimiter {
	if limit <= 0 {
		return nil
	}
	return &fakeTokenLimiter{limit: limit}
}

func (l *fakeTokenLimiter) Probe(tokens int64) time.Duration {
	if tokens > l.limit {
		return repository.InfDuration
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.used+tokens <= l.limit {
		return 0
	}
	return time.Second
}

func (l *fakeTokenLimiter) Reserve(tokens int64) (repository.TokenReservation, error) {
	if tokens > l.limit {
		return nil, entity.ErrTokenQuotaExhausted
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	available := l.used+tokens <= l.limit
	if available {
		l.used += tokens
	}
	return &fakeTokenReservation{
		limiter:  l,
		reserved: tokens,
		acquired: available,
	}, nil
}

type fakeTokenReservation struct {
	limiter  *fakeTokenLimiter
	reserved int64
	acquired bool
	released bool
}

func (r *fakeTokenReservation) Delay() time.Duration {
	if r.acquired {
		return 0
	}
	return time.Second
}

func (r *fakeTokenReservation) Wait(ctx context.Context) error {
	if r.acquired || r.released {
		return nil
	}
	<-ctx.Done()
	return ctx.Err()
}

func (r *fakeTokenReservation) Cancel() {
	if r.released {
		return
	}
	if r.acquired {
		r.limiter.mu.Lock()
		r.limiter.used = max(0, r.limiter.used-r.reserved)
		r.limiter.mu.Unlock()
	}
	r.released = true
}

func (r *fakeTokenReservation) Complete() {
	r.released = true
}

func (r *fakeTokenReservation) CompleteWithActual(actualTokens int64) {
	if r.released {
		return
	}
	if r.acquired {
		r.limiter.mu.Lock()
		r.limiter.used = max(0, r.limiter.used-r.reserved+actualTokens)
		r.limiter.mu.Unlock()
	}
	r.released = true
}
