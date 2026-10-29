package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"strings"

	"github.com/yourtionguo/CodeAtlas/internal/source"
)

var (
	ErrInvalidScope      = errors.New("invalid_scope")
	ErrScopeUnavailable  = errors.New("scope_unavailable")
	ErrSourceUnavailable = errors.New("source_identity_unavailable")
	ErrFileOutsideScope  = errors.New("file_not_in_scope")
	ErrEvidenceTooLarge  = errors.New("evidence_too_large")
)

type readSessionKey struct{}
type readSession struct {
	db           *DB
	tx           *sql.Tx
	scopes       map[string]source.ReadScope
	publications map[string]*IndexPublication
}

func (db *DB) readTx(ctx context.Context) *sql.Tx {
	if session, ok := ctx.Value(readSessionKey{}).(*readSession); ok && session.db == db {
		return session.tx
	}
	return nil
}

// WithReadScope checks publication and executes every context-aware repository
// read in the same PostgreSQL snapshot. A replaced generation is never silently
// substituted. Callers must finish their work before the callback returns.
func (db *DB) WithReadScope(ctx context.Context, scope source.ReadScope, read func(context.Context, *IndexPublication) error) error {
	return db.WithReadScopes(ctx, []source.ReadScope{scope}, func(ctx context.Context, pubs map[string]*IndexPublication) error {
		id, _ := uuid.Parse(scope.RepoID)
		return read(ctx, pubs[id.String()])
	})
}

// WithReadScopes pins all selected repositories to a single MVCC snapshot.
func (db *DB) WithReadScopes(ctx context.Context, scopes []source.ReadScope, read func(context.Context, map[string]*IndexPublication) error) error {
	if len(scopes) == 0 || len(scopes) > 32 || read == nil {
		return ErrInvalidScope
	}
	normal := make([]source.ReadScope, 0, len(scopes))
	selected := map[string]source.ReadScope{}
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return fmt.Errorf("%w: %v", ErrInvalidScope, err)
		}
		id, _ := uuid.Parse(scope.RepoID)
		generation, _ := uuid.Parse(scope.Generation)
		scope.RepoID = id.String()
		scope.Generation = generation.String()
		scope.Revision = strings.ToLower(scope.Revision)
		if _, ok := selected[scope.RepoID]; ok {
			return fmt.Errorf("%w: duplicate repository scope", ErrInvalidScope)
		}
		selected[scope.RepoID] = scope
		normal = append(normal, scope)
	}
	if db.session(ctx) != nil || db.readTx(ctx) != nil {
		return fmt.Errorf("%w: nested database session", ErrInvalidScope)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	pubs := map[string]*IndexPublication{}
	readCtx := source.WithScopes(context.WithValue(ctx, readSessionKey{}, &readSession{db: db, tx: tx, scopes: selected, publications: pubs}), normal)
	for _, scope := range normal {
		repo, err := NewRepositoryRepository(db).GetByID(readCtx, scope.RepoID)
		if err != nil {
			return err
		}
		if repo == nil {
			return ErrScopeUnavailable
		}
		encoded, err := json.Marshal(repo.Metadata["index_publication"])
		if err != nil {
			return err
		}
		var publication IndexPublication
		if err := json.Unmarshal(encoded, &publication); err != nil {
			return fmt.Errorf("%w: invalid publication", ErrScopeUnavailable)
		}
		if publication.Generation != scope.Generation || publication.StructureStatus != "structure_ready" ||
			publication.Revision != strings.ToLower(scope.Revision) || repo.CommitHash != publication.Revision {
			return ErrScopeUnavailable
		}
		if publication.RevisionStatus == source.GitContentVerified && (publication.Manifest == nil || len(publication.Manifest.Digest) != 64 || publication.Manifest.Files < 1) {
			return ErrScopeUnavailable
		}
		pubs[scope.RepoID] = &publication
	}
	if err := read(readCtx, pubs); err != nil {
		return err
	}
	return tx.Commit()
}

// ResolveScopedSourceRefs is shared by search, QA and graph reads. Every symbol
// must belong to an explicitly pinned repo and have a usable indexed identity.
func ResolveScopedSourceRefs(ctx context.Context, ids []string) (map[string]*source.Ref, error) {
	session, ok := ctx.Value(readSessionKey{}).(*readSession)
	if !ok {
		if source.IsScoped(ctx) {
			return nil, ErrInvalidScope
		}
		return nil, nil
	}
	unique := map[string]bool{}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return nil, ErrSourceUnavailable
		}
		if !unique[id] {
			unique[id] = true
			keys = append(keys, id)
		}
	}
	if len(keys) > 4096 {
		return nil, ErrEvidenceTooLarge
	}
	refs := map[string]*source.Ref{}
	if len(keys) == 0 {
		return refs, nil
	}
	rows, err := session.db.QueryContext(ctx, `SELECT s.symbol_id,f.repo_id,f.path,f.checksum,f.size,s.start_byte,s.end_byte
		FROM symbols s JOIN files f ON f.file_id=s.file_id WHERE s.symbol_id=ANY($1)`, pq.Array(keys))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, repo, path, checksum string
		var size, start, end int64
		if err := rows.Scan(&id, &repo, &path, &checksum, &size, &start, &end); err != nil {
			return nil, err
		}
		scope, ok := session.scopes[repo]
		if !ok {
			return nil, fmt.Errorf("%w: symbol repository outside selected scopes", ErrSourceUnavailable)
		}
		ref, err := source.NewRef(scope, path, checksum, session.publications[repo].RevisionStatus, start, end, size)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrSourceUnavailable, err)
		}
		refs[id] = ref
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(refs) != len(keys) {
		return nil, ErrSourceUnavailable
	}
	return refs, nil
}

const scopedEvidenceLimit = 1000

type FileEvidence struct {
	*File
	SourceRef *source.Ref `json:"source_ref"`
}
type ScopedFiles struct {
	Scope source.ReadScope `json:"scope"`
	Files []FileEvidence   `json:"files"`
	Total int              `json:"total"`
}
type SymbolEvidence struct {
	*Symbol
	SourceRef *source.Ref `json:"source_ref"`
}
type ScopedSymbols struct {
	Scope   source.ReadScope `json:"scope"`
	File    FileEvidence     `json:"file"`
	Symbols []SymbolEvidence `json:"symbols"`
	Total   int              `json:"total"`
}

func fileEvidence(scope source.ReadScope, pub *IndexPublication, file *File) (FileEvidence, error) {
	ref, err := source.NewRef(scope, file.Path, file.Checksum, pub.RevisionStatus, 0, file.Size, file.Size)
	if err != nil {
		return FileEvidence{}, fmt.Errorf("%w: %v", ErrSourceUnavailable, err)
	}
	return FileEvidence{File: file, SourceRef: ref}, nil
}

func (r *RepositoryRepository) ReadFiles(ctx context.Context, scope source.ReadScope) (*ScopedFiles, error) {
	result := &ScopedFiles{Scope: scope, Files: []FileEvidence{}}
	err := r.db.WithReadScope(ctx, scope, func(ctx context.Context, pub *IndexPublication) error {
		rows, err := r.db.QueryContext(ctx, `SELECT file_id,repo_id,path,language,size,checksum,created_at,updated_at FROM files
			WHERE repo_id=$1 AND file_id<>$2 ORDER BY path LIMIT $3`, scope.RepoID, source.ExternalFileID, scopedEvidenceLimit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			f := &File{}
			if err := rows.Scan(&f.FileID, &f.RepoID, &f.Path, &f.Language, &f.Size, &f.Checksum, &f.CreatedAt, &f.UpdatedAt); err != nil {
				return err
			}
			if len(result.Files) == scopedEvidenceLimit {
				return ErrEvidenceTooLarge
			}
			evidence, err := fileEvidence(scope, pub, f)
			if err != nil {
				return err
			}
			result.Files = append(result.Files, evidence)
		}
		result.Total = len(result.Files)
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (r *RepositoryRepository) ReadFileSymbols(ctx context.Context, scope source.ReadScope, fileID string) (*ScopedSymbols, error) {
	result := &ScopedSymbols{Scope: scope, Symbols: []SymbolEvidence{}}
	err := r.db.WithReadScope(ctx, scope, func(ctx context.Context, pub *IndexPublication) error {
		file, err := NewFileRepository(r.db).GetByID(ctx, fileID)
		if err != nil {
			return err
		}
		if file == nil || !strings.EqualFold(file.RepoID, scope.RepoID) || file.FileID == source.ExternalFileID {
			return ErrFileOutsideScope
		}
		result.File, err = fileEvidence(scope, pub, file)
		if err != nil {
			return err
		}
		rows, err := r.db.QueryContext(ctx, `SELECT symbol_id,file_id,name,kind,COALESCE(signature,''),start_line,end_line,start_byte,end_byte,
			COALESCE(docstring,''),COALESCE(semantic_summary,''),created_at FROM symbols WHERE file_id=$1 ORDER BY start_line,start_byte,symbol_id LIMIT $2`, fileID, scopedEvidenceLimit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			s := &Symbol{}
			if err := rows.Scan(&s.SymbolID, &s.FileID, &s.Name, &s.Kind, &s.Signature, &s.StartLine, &s.EndLine, &s.StartByte, &s.EndByte, &s.Docstring, &s.SemanticSummary, &s.CreatedAt); err != nil {
				return err
			}
			if len(result.Symbols) == scopedEvidenceLimit {
				return ErrEvidenceTooLarge
			}
			ref, err := source.NewRef(scope, file.Path, file.Checksum, pub.RevisionStatus, int64(s.StartByte), int64(s.EndByte), file.Size)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrSourceUnavailable, err)
			}
			result.Symbols = append(result.Symbols, SymbolEvidence{Symbol: s, SourceRef: ref})
		}
		result.Total = len(result.Symbols)
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
