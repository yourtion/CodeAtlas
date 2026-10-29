package source

import (
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const ExternalFileID = "00000000-0000-0000-0000-000000000000"
const ExternalFilePath = "__external__"

type ReadScope struct {
	RepoID     string `json:"repo_id"`
	Revision   string `json:"revision"`
	Generation string `json:"generation"`
}

func (s ReadScope) Validate() error {
	if _, err := uuid.Parse(s.RepoID); err != nil {
		return fmt.Errorf("invalid scope repo_id")
	}
	if _, err := uuid.Parse(s.Generation); err != nil {
		return fmt.Errorf("invalid scope generation")
	}
	if s.Revision != "" {
		if len(s.Revision) != 40 && len(s.Revision) != 64 {
			return fmt.Errorf("scope revision must be a full commit hash")
		}
		if _, err := hex.DecodeString(s.Revision); err != nil {
			return fmt.Errorf("invalid scope revision")
		}
	}
	return nil
}

type ByteRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// Ref describes indexed identity, not verified Git provenance or stored source
// availability. ByteRange is half-open and refers to original file bytes.
type Ref struct {
	ReadScope
	Path           string    `json:"path"`
	ContentHash    string    `json:"content_hash"`
	ByteRange      ByteRange `json:"byte_range"`
	RevisionStatus string    `json:"revision_status"`
}

func RepositoryPath(value string) (string, error) {
	clean := path.Clean(value)
	if value == "" || !utf8.ValidString(value) || path.IsAbs(value) || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.ContainsAny(value, "\\\x00") || strings.Contains(strings.Split(clean, "/")[0], ":") || clean == ExternalFilePath {
		return "", fmt.Errorf("invalid repository-relative path: %q", value)
	}
	return clean, nil
}

func NewRef(scope ReadScope, pathValue, checksum, status string, start, end, size int64) (*Ref, error) {
	if err := scope.Validate(); err != nil {
		return nil, err
	}
	normal, err := RepositoryPath(pathValue)
	if err != nil || normal != pathValue {
		return nil, fmt.Errorf("source path is not canonical repository-relative")
	}
	if len(checksum) != 64 {
		return nil, fmt.Errorf("source checksum must be SHA-256")
	}
	if _, err := hex.DecodeString(checksum); err != nil {
		return nil, fmt.Errorf("source checksum must be SHA-256")
	}
	if size < 0 || start < 0 || end < start || end > size {
		return nil, fmt.Errorf("source byte range is outside the indexed file")
	}
	if status != "reported" && status != "version_unknown" && status != GitContentVerified {
		return nil, fmt.Errorf("unsupported revision status")
	}
	if (status == "version_unknown") != (scope.Revision == "") {
		return nil, fmt.Errorf("revision status contradicts scope")
	}
	return &Ref{ReadScope: scope, Path: normal, ContentHash: strings.ToLower(checksum), RevisionStatus: status, ByteRange: ByteRange{Start: start, End: end}}, nil
}
