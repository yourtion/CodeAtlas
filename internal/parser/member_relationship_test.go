package parser

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMemberReadsAreReferences(t *testing.T) {
	for _, tc := range []struct{ language, extension, source string }{
		{"kotlin", "kt", "fun use(client: Client) { client.ping(); val label = client.name }"},
		{"swift", "swift", "func use(_ client: Client) { client.ping(); let label = client.name }"},
	} {
		t.Run(tc.language, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source."+tc.extension)
			require.NoError(t, os.WriteFile(path, []byte(tc.source), 0600))
			ts, err := NewTreeSitterParser()
			require.NoError(t, err)
			var parsed *ParsedFile
			file := ScannedFile{Path: path, AbsPath: path, Language: tc.language}
			if tc.language == "kotlin" {
				parsed, err = NewKotlinParser(ts).Parse(file)
			} else {
				parsed, err = NewSwiftParser(ts).Parse(file)
			}
			require.NoError(t, err)
			foundCall, foundReference := false, false
			for _, dep := range parsed.Dependencies {
				if dep.Target == "client.ping" {
					require.Equal(t, "call", dep.Type)
					foundCall = true
				}
				if dep.Target == "client.name" {
					require.Equal(t, "reference", dep.Type)
					foundReference = true
				}
			}
			require.True(t, foundCall, "receiver method disappeared")
			require.True(t, foundReference, "member read disappeared")
		})
	}
}
