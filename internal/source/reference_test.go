package source

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReferenceByteIdentity(t *testing.T) {
	scope := ReadScope{RepoID: uuid.NewString(), Generation: uuid.NewString(), Revision: strings.Repeat("a", 40)}
	ref, err := NewRef(scope, "src/中文.go", strings.Repeat("B", 64), "reported", 3, 6, int64(len("中文\r\n")))
	require.NoError(t, err)
	require.Equal(t, int64(3), ref.ByteRange.End-ref.ByteRange.Start)
	require.Equal(t, strings.Repeat("b", 64), ref.ContentHash)
	for _, scenario := range []string{"old_path", "unknown_hash", "invalid_hash", "negative", "overflow", "inverted", "status", "revision_status", "invalid_scope"} {
		t.Run(scenario, func(t *testing.T) {
			p, hash, status, start, end, s := "src/main.go", strings.Repeat("a", 64), "reported", int64(0), int64(8), scope
			switch scenario {
			case "old_path":
				p = "/tmp/main.go"
			case "unknown_hash":
				hash = "checksum"
			case "invalid_hash":
				hash = strings.Repeat("z", 64)
			case "negative":
				start = -1
			case "overflow":
				end = 9
			case "inverted":
				start = 9
			case "status":
				status = "verified"
			case "revision_status":
				status = "version_unknown"
			case "invalid_scope":
				s.Generation = ""
			}
			_, err := NewRef(s, p, hash, status, start, end, 8)
			require.Error(t, err)
		})
	}
}
