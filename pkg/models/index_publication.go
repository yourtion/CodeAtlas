package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/source"
)

// IndexPublication identifies a committed structure. Reported revisions have
// not yet been checked against a Git/content manifest and are not provenance.
type IndexPublication struct {
	Generation      string                  `json:"generation"`
	Revision        string                  `json:"revision"`
	RevisionStatus  string                  `json:"revision_status"`
	StructureStatus string                  `json:"structure_status"`
	IdentityScheme  string                  `json:"identity_scheme"`
	Manifest        *source.ManifestReceipt `json:"manifest,omitempty"`
}

// EnsureIdentity does not overwrite the metadata of an existing publication.
func (r *RepositoryRepository) EnsureIdentity(ctx context.Context, repo *Repository) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO repositories(repo_id,name,url,branch,commit_hash,metadata)
		VALUES($1,$2,$3,$4,'','{}') ON CONFLICT(repo_id) DO NOTHING`, repo.RepoID, repo.Name, repo.URL, repo.Branch)
	return err
}

func (r *RepositoryRepository) PublishIndexTx(ctx context.Context, tx *sql.Tx, repo *Repository, identityScheme string, manifest *source.ManifestReceipt) (*IndexPublication, error) {
	p := &IndexPublication{Generation: uuid.NewString(), Revision: repo.CommitHash,
		RevisionStatus: "version_unknown", StructureStatus: "structure_ready"}
	p.IdentityScheme = identityScheme
	if p.Revision != "" {
		p.RevisionStatus = "reported"
	}
	if manifest != nil {
		p.RevisionStatus = source.GitContentVerified
		p.Manifest = manifest
	}
	data, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE repositories SET name=$2,url=$3,branch=$4,commit_hash=$5,
		metadata=COALESCE(metadata,'{}'::jsonb) || jsonb_build_object('index_publication',$6::jsonb), updated_at=NOW()
		WHERE repo_id=$1`, repo.RepoID, repo.Name, repo.URL, repo.Branch, repo.CommitHash, string(data))
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, fmt.Errorf("repository identity missing during publication: %s", repo.RepoID)
	}
	return p, nil
}
