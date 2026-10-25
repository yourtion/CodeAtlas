package indexer

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
)

// StageEvent reports work separately from durable writes. A completed stage in
// a transaction can have Processed > 0 and Committed == 0.
type StageEvent struct {
	RunID     string    `json:"run_id"`
	RepoID    string    `json:"repo_id,omitempty"`
	Stage     string    `json:"stage"`
	Status    string    `json:"status"`
	ElapsedMS int64     `json:"elapsed_ms"`
	Processed int       `json:"processed"`
	Committed int       `json:"committed"`
	Total     int       `json:"total"`
	Unit      string    `json:"unit"`
	Time      time.Time `json:"time"`
}

type StageObserver func(StageEvent)

type observationKey struct{}

type observation struct {
	runID    string
	repoID   string
	observer StageObserver
	mu       sync.Mutex
	failed   string
}

// WithStageObserver starts a run. Observers must return promptly; events contain
// only counts and identity, never source text, credentials or vectors.
func WithStageObserver(ctx context.Context, observer StageObserver) context.Context {
	return context.WithValue(ctx, observationKey{}, &observation{runID: uuid.NewString(), observer: observer})
}

// LogStageEvent is the API's structured, bounded diagnostic sink.
func LogStageEvent(event StageEvent) {
	slog.Info("index_stage", "run_id", event.RunID, "repo_id", event.RepoID,
		"stage", event.Stage, "status", event.Status, "elapsed_ms", event.ElapsedMS,
		"processed", event.Processed, "committed", event.Committed,
		"total", event.Total, "unit", event.Unit)
}

func (idx *Indexer) observeRun(ctx context.Context) context.Context {
	obs, _ := ctx.Value(observationKey{}).(*observation)
	if obs == nil {
		ctx = WithStageObserver(ctx, func(e StageEvent) {
			idx.logger.InfoWithFields("index_stage", LogField{Key: "event", Value: e})
		})
		obs = ctx.Value(observationKey{}).(*observation)
	}
	// Keep per-call state separate even when a caller reuses its context.
	return context.WithValue(ctx, observationKey{}, &observation{
		runID: obs.runID, repoID: idx.config.RepoID, observer: obs.observer,
	})
}

// StageSpan emits at most one progress event per second, plus lifecycle events.
// Callers report cumulative counts; progress is sampled without extra SQL.
type StageSpan struct {
	ctx       context.Context
	obs       *observation
	event     StageEvent
	start     time.Time
	last      time.Time
	processed int
}

func StartStage(ctx context.Context, stage, unit string, total int) *StageSpan {
	obs, _ := ctx.Value(observationKey{}).(*observation)
	s := &StageSpan{ctx: ctx, obs: obs, start: time.Now(), event: StageEvent{Stage: stage, Unit: unit, Total: total}}
	s.emit("started", 0, 0)
	return s
}

func (s *StageSpan) emit(status string, processed, committed int) {
	if s.obs == nil {
		return
	}
	s.obs.mu.Lock()
	defer s.obs.mu.Unlock()
	if status == "failed" || status == "canceled" || status == "timed_out" {
		if s.obs.failed == "" || (s.event.Stage != "run" && s.event.Stage != "structure" && s.event.Stage != "embedding") {
			s.obs.failed = s.event.Stage
		}
	}
	e := s.event
	e.RunID, e.RepoID = s.obs.runID, s.obs.repoID
	e.Time, e.ElapsedMS = time.Now().UTC(), time.Since(s.start).Milliseconds()
	e.Status, e.Processed, e.Committed = status, processed, committed
	if s.obs.observer != nil {
		s.obs.observer(e)
	}
}

func (s *StageSpan) Progress(processed int) {
	s.processed = processed
	if time.Since(s.last) >= time.Second {
		s.emit("progress", processed, 0)
		s.last = time.Now()
	}
}

func (s *StageSpan) Finish(err error, processed, committed int) {
	status := "completed"
	if err != nil {
		status = "failed"
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(s.ctx.Err(), context.DeadlineExceeded) {
			status = "timed_out"
		} else if errors.Is(err, context.Canceled) || errors.Is(s.ctx.Err(), context.Canceled) {
			status = "canceled"
		}
	}
	s.emit(status, processed, committed)
}

func observeStage(ctx context.Context, stage, unit string, total int, fn func() error) error {
	s := StartStage(ctx, stage, unit, total)
	err := fn()
	processed := total
	if err != nil {
		processed = 0
	}
	committed := 0
	if stage == "repository" || stage == "external_file" {
		committed = processed
	}
	s.Finish(err, processed, committed)
	return err
}
