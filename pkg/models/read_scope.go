package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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
	db *DB
	tx *sql.Tx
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
	if err := scope.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidScope, err)
	}
	if db.session(ctx) != nil || db.readTx(ctx) != nil {
		return fmt.Errorf("%w: nested database session", ErrInvalidScope)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	readCtx := context.WithValue(ctx, readSessionKey{}, &readSession{db: db, tx: tx})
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
	if err := read(readCtx, &publication); err != nil {
		return err
	}
	return tx.Commit()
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
