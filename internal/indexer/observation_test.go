package indexer

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
)

func observationInput() *schema.ParseOutput {
	return &schema.ParseOutput{Metadata: schema.ParseMetadata{Version: "test"}, Files: []schema.File{
		{FileID: uuid.NewString(), Path: "main.go", Language: "go", Checksum: "checksum"},
	}}
}

func TestObservationSharedBySyncAndProgress(t *testing.T) {
	var stages [][]string
	for _, progress := range []bool{false, true} {
		idx, fake := newIndexerWithFake(t)
		fake.writeDataResult = &WriteResult{FilesProcessed: 1, NodesCreated: 42}
		var events []StageEvent
		ctx := WithStageObserver(context.Background(), func(e StageEvent) { events = append(events, e) })
		var result *IndexResult
		var err error
		if progress {
			// No reader: progress delivery must not block the actual pipeline.
			result, err = idx.IndexWithProgress(ctx, observationInput(), make(chan IndexProgress))
		} else {
			result, err = idx.Index(ctx, observationInput())
		}
		if err != nil || result.Status != "success" || result.NodesCreated != 42 {
			t.Fatalf("progress=%v: result=%+v err=%v", progress, result, err)
		}
		var names []string
		for _, event := range events {
			if event.RunID != result.RunID || event.RepoID != result.RepoID {
				t.Fatalf("event identity differs from receipt: %+v", event)
			}
			names = append(names, event.Stage+":"+event.Status)
		}
		stages = append(stages, names)
	}
	if !reflect.DeepEqual(stages[0], stages[1]) {
		t.Fatalf("sync/progress differ: %v", stages)
	}
}

func TestObservationDoesNotCommitFailedStructure(t *testing.T) {
	idx, fake := newIndexerWithFake(t)
	fake.writeDataResult = &WriteResult{FilesProcessed: 100, NodesCreated: 999}
	fake.writeDataErr = errors.New("write failed")
	var events []StageEvent
	ctx := WithStageObserver(context.Background(), func(e StageEvent) { events = append(events, e) })
	result, err := idx.Index(ctx, observationInput())
	if err == nil || result.FilesProcessed != 0 || result.NodesCreated != 0 || result.Summary["embedding_status"] != "not_started" {
		t.Fatalf("failed structure reported as durable: %+v, %v", result, err)
	}
	for _, e := range events {
		if (e.Stage == "structure" && e.Committed != 0) || e.Stage == "embedding" {
			t.Fatalf("failed structure reported committed work or ran embedding: %+v", e)
		}
	}
}

func TestObservationProgressIsBounded(t *testing.T) {
	var events []StageEvent
	ctx := WithStageObserver(context.Background(), func(e StageEvent) { events = append(events, e) })
	span := StartStage(ctx, "ast_write", "nodes", 100000)
	for i := 1; i <= 100000; i++ {
		span.Progress(i)
	}
	span.Finish(context.Canceled, span.processed, 0)
	if len(events) > 4 || events[len(events)-1].Status != "canceled" || events[len(events)-1].Committed != 0 {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestProgressPreservesEmbeddingFailure(t *testing.T) {
	for _, progress := range []bool{false, true} {
		idx, fake := newIndexerWithFake(t)
		idx.config.SkipVectors = false
		idx.embedder = &OpenAIEmbedder{} // fake executor supplies the actual outcome
		fake.writeDataResult = &WriteResult{FilesProcessed: 1, NodesCreated: 42}
		fake.embedResult = &EmbedResult{VectorsCreated: 17, Errors: []EmbedError{{Message: "model unavailable"}}}
		var result *IndexResult
		var err error
		if progress {
			result, err = idx.IndexWithProgress(context.Background(), observationInput(), make(chan IndexProgress, 20))
		} else {
			result, err = idx.Index(context.Background(), observationInput())
		}
		if err != nil || result.Status != "success_with_warnings" || len(result.Errors) != 1 || result.Summary["embedding_status"] != "failed" || result.NodesCreated != 42 || result.VectorsCreated != 17 {
			t.Fatalf("progress=%v lost committed structure or model failure: %+v, %v", progress, result, err)
		}
	}
}

func TestCanceledAfterCommitKeepsDurableCounts(t *testing.T) {
	idx, fake := newIndexerWithFake(t)
	idx.config.SkipVectors = false
	idx.embedder = &OpenAIEmbedder{}
	fake.writeDataResult = &WriteResult{FilesProcessed: 1, NodesCreated: 42}
	fake.embedResult = &EmbedResult{VectorsCreated: 3}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = WithStageObserver(ctx, func(e StageEvent) {
		if e.Stage == "embedding" && e.Status == "completed" {
			cancel()
		}
	})
	result, err := idx.Index(ctx, observationInput())
	if !errors.Is(err, context.Canceled) || result.Status != "failed" || result.FilesProcessed != 1 || result.NodesCreated != 42 || result.VectorsCreated != 3 || result.Summary["failed_stage"] != "run" {
		t.Fatalf("late cancellation lost durable counts or diagnosis: %+v, %v", result, err)
	}
}
