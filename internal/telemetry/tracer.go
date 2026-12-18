package telemetry

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"agy-orchestrator/internal/domain"
)

type TraceSpanSink interface {
	InsertTraceSpan(ctx context.Context, sp *domain.TraceSpan) error
}

type TracerOpts struct {
	Store           TraceSpanSink
	TracesDir       string
	OTLP            *OTLPClient
	OnEvent         func(domain.SSEEvent)
	Secrets         []string
	Logger          *slog.Logger
	MaxPayloadBytes int
}

type Tracer struct {
	store     TraceSpanSink
	fileStore *TraceFileStore
	otlp      *OTLPClient
	redactor  *Redactor
	logger    *slog.Logger

	eventMu       sync.RWMutex
	onEvent       func(domain.SSEEvent)
	lastPruneUnix atomic.Int64
}

func NewOperationalLogger(w io.Writer, redactor *Redactor) *slog.Logger {
	if w == nil {
		w = os.Stderr
	}
	if redactor == nil {
		redactor = NewRedactor()
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: slog.LevelInfo,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindString {
				return slog.String(a.Key, redactor.Redact(a.Value.String()))
			}
			return a
		},
	})
	return slog.New(h)
}

func NewTracer(opts TracerOpts) *Tracer {
	redactor := NewRedactor(opts.Secrets...)
	var fs *TraceFileStore
	if strings.TrimSpace(opts.TracesDir) != "" {
		fs = NewTraceFileStore(opts.TracesDir, redactor)
		if opts.MaxPayloadBytes > 0 {
			fs.SetMaxPayloadBytes(opts.MaxPayloadBytes)
		}
	}
	logger := opts.Logger
	if logger == nil {
		logger = NewOperationalLogger(os.Stderr, redactor)
	}
	return &Tracer{
		store:     opts.Store,
		fileStore: fs,
		otlp:      opts.OTLP,
		redactor:  redactor,
		logger:    logger,
		onEvent:   opts.OnEvent,
	}
}

func (t *Tracer) SetEventSink(fn func(domain.SSEEvent)) {
	if t == nil {
		return
	}
	t.eventMu.Lock()
	t.onEvent = fn
	t.eventMu.Unlock()
}

func (t *Tracer) FileStore() *TraceFileStore {
	if t == nil {
		return nil
	}
	return t.fileStore
}

func (t *Tracer) Redactor() *Redactor {
	if t == nil {
		return NewRedactor()
	}
	return t.redactor
}

func (t *Tracer) RecordSpan(ctx context.Context, sp domain.TraceSpan, payload *domain.TracePayload) domain.TraceSpan {
	if t == nil {
		return sp
	}
	now := time.Now().UTC()
	if strings.TrimSpace(sp.ID) == "" {
		sp.ID = domain.NewID("spn")
	}
	if strings.TrimSpace(sp.TraceID) == "" {
		sp.TraceID = sp.RunID
	}
	var startT, endT time.Time
	if parsed, err := time.Parse(time.RFC3339Nano, sp.StartedAt); err == nil {
		startT = parsed
	}
	if parsed, err := time.Parse(time.RFC3339Nano, sp.EndedAt); err == nil {
		endT = parsed
	}
	if startT.IsZero() {
		if !endT.IsZero() && sp.DurationMs > 0 {
			startT = endT.Add(-time.Duration(sp.DurationMs) * time.Millisecond)
		} else {
			startT = now
		}
	}
	if endT.IsZero() || endT.Before(startT) {
		if sp.DurationMs > 0 {
			endT = startT.Add(time.Duration(sp.DurationMs) * time.Millisecond)
		} else {
			endT = startT
		}
	}
	sp.StartedAt = startT.UTC().Format(time.RFC3339Nano)
	sp.EndedAt = endT.UTC().Format(time.RFC3339Nano)
	if sp.DurationMs <= 0 {
		sp.DurationMs = endT.Sub(startT).Milliseconds()
		if sp.DurationMs < 0 {
			sp.DurationMs = 0
		}
	}
	if sp.ErrorMessage != "" {
		sp.ErrorMessage = t.redactor.Redact(sp.ErrorMessage)
	}
	if strings.TrimSpace(sp.Status) == "" {
		if sp.ErrorMessage != "" {
			sp.Status = domain.SpanStatusError
		} else {
			sp.Status = domain.SpanStatusOK
		}
	}
	if payload != nil && t.fileStore != nil {
		p := *payload
		p.SpanID = sp.ID
		p.RunID = sp.RunID
		p.RoomID = sp.RoomID
		p.SpanKind = sp.SpanKind
		p.Name = sp.Name
		if ref, err := t.fileStore.AppendPayload(p); err == nil && ref != "" {
			sp.PayloadRef = ref
		}
	}
	if t.store != nil {
		_ = t.store.InsertTraceSpan(ctx, &sp)
	}
	t.eventMu.RLock()
	fn := t.onEvent
	t.eventMu.RUnlock()
	if fn != nil && sp.RoomID != "" {
		fn(domain.SSEEvent{Type: "trace.span", RoomID: sp.RoomID, Payload: sp})
	}
	if t.otlp != nil {
		t.otlp.EmitSpan(sp.Name, sp.Status, startT, endT, sp.Attributes)
	}
	if t.fileStore != nil && now.Unix()-t.lastPruneUnix.Load() > 3600 {
		t.lastPruneUnix.Store(now.Unix())
		go func() { _ = t.fileStore.Prune(DefaultRetentionAge, DefaultMaxTraceFiles) }()
	}
	return sp
}
