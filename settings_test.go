package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// Quick changes from several callers must leave the file holding the same value as memory: the last one stored.
func TestSetKeepsFileInStepWithMemory(t *testing.T) {
	for round := 0; round < 20; round++ {
		s := &Settings{path: filepath.Join(t.TempDir(), "settings.json"), values: map[string]any{}}
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				if err := s.Set("n", float64(i), "test"); err != nil {
					t.Error(err)
				}
			}(i)
		}
		wg.Wait()
		data, err := os.ReadFile(s.path)
		if err != nil {
			t.Fatal(err)
		}
		var onDisk map[string]any
		if err := json.Unmarshal(data, &onDisk); err != nil {
			t.Fatal(err)
		}
		if onDisk["n"] != s.All()["n"] {
			t.Fatalf("round %d: file has %v, memory has %v", round, onDisk["n"], s.All()["n"])
		}
		info, _ := os.Stat(s.path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", info.Mode().Perm())
		}
	}
}
