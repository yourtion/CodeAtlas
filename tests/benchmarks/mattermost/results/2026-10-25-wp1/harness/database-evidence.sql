-- Read-only evidence after NORMAL indexing. No diagnostic text/vector injection.
WITH vector_details AS (
    SELECT v.*, f.repo_id, f.path, f.language
    FROM vectors v
    LEFT JOIN symbols s ON v.entity_type = 'symbol' AND s.symbol_id = v.entity_id
    LEFT JOIN files f ON f.file_id = s.file_id
), samples AS (
    SELECT DISTINCT ON (language)
        language, vector_id, entity_id, path, content, embedding::text::json AS embedding
    FROM vector_details WHERE embedding IS NOT NULL
    ORDER BY language, length(content) DESC, entity_id
)
SELECT json_build_object(
    'repositories', (SELECT json_agg(json_build_object('repo_id', repo_id, 'name', name, 'commit_hash', commit_hash) ORDER BY name) FROM repositories),
    'files', (SELECT count(*) FROM files),
    'symbols', (SELECT count(*) FROM symbols),
    'ast_nodes', (SELECT count(*) FROM ast_nodes),
    'edges', (SELECT count(*) FROM edges),
    'cross_repo_symbol_edges', (SELECT count(*) FROM edges e
        JOIN symbols s ON s.symbol_id=e.source_id JOIN symbols t ON t.symbol_id=e.target_id
        JOIN files sf ON sf.file_id=s.file_id JOIN files tf ON tf.file_id=t.file_id WHERE sf.repo_id<>tf.repo_id),
    'vector_stats', (SELECT json_build_object(
        'rows', count(*), 'null_embeddings', count(*) FILTER (WHERE embedding IS NULL),
        'min_dimensions', min(vector_dims(embedding)), 'max_dimensions', max(vector_dims(embedding)),
        'min_norm', min(vector_norm(embedding)), 'max_norm', max(vector_norm(embedding))) FROM vectors),
    'by_model', (SELECT json_agg(row_to_json(t)) FROM (
        SELECT model, vector_dims(embedding) AS dimensions, count(*) AS rows
        FROM vectors GROUP BY model, vector_dims(embedding) ORDER BY model) t),
    'chunks', (SELECT json_agg(json_build_object(
        'entity_id', entity_id, 'chunk_index', chunk_index, 'entity_type', entity_type,
        'model', model, 'content_md5', md5(content), 'repo_id', repo_id,
        'path', path, 'dimensions', vector_dims(embedding)) ORDER BY entity_id,chunk_index) FROM vector_details),
    'samples', (SELECT json_agg(row_to_json(samples) ORDER BY language) FROM samples)
);
