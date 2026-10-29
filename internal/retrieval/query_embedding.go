package retrieval

import (
	"context"

	"github.com/yourtionguo/CodeAtlas/internal/indexer"
)

type embeddingKey struct{}
type queryEmbedding struct {
	query  string
	vector []float32
}

// PrepareEmbedding performs model I/O before a scoped SQL snapshot is opened.
func PrepareEmbedding(ctx context.Context, embedder indexer.Embedder, query, mode string) (context.Context, error) {
	if mode == "keyword" {
		return ctx, nil
	}
	vector, err := embedder.GenerateEmbedding(ctx, query)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, embeddingKey{}, queryEmbedding{query: query, vector: vector}), nil
}
func QueryEmbedding(ctx context.Context, embedder indexer.Embedder, query string) ([]float32, error) {
	if prepared, ok := ctx.Value(embeddingKey{}).(queryEmbedding); ok && prepared.query == query {
		return prepared.vector, nil
	}
	return embedder.GenerateEmbedding(ctx, query)
}
