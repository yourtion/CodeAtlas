package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/client"
)

func loadReadScopes(filename string) ([]source.ReadScope, error) {
	if filename == "" {
		return nil, nil
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16385))
	if err != nil {
		return nil, err
	}
	if len(data) > 16384 {
		return nil, fmt.Errorf("scope file exceeds 16 KiB")
	}
	var scopes []source.ReadScope
	if err := json.Unmarshal(data, &scopes); err != nil {
		return nil, err
	}
	if len(scopes) == 0 || len(scopes) > 32 {
		return nil, fmt.Errorf("scope file must contain 1 to 32 scopes")
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return nil, err
		}
		if seen[scope.RepoID] {
			return nil, fmt.Errorf("duplicate repository scope")
		}
		seen[scope.RepoID] = true
	}
	return scopes, nil
}

func saveIndexScope(filename string, response *client.IndexResponse) error {
	value, ok := response.Summary["index_publication"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("index receipt has no published generation")
	}
	revision, _ := value["revision"].(string)
	generation, _ := value["generation"].(string)
	scope := source.ReadScope{RepoID: response.RepoID, Revision: revision, Generation: generation}
	if err := scope.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent([]source.ReadScope{scope}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filename, append(data, '\n'), 0600)
}
