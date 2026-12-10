package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pandanrain/airhelm/local/model"
)

func TestLocalStore_SQLiteMigrationAndReload(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "tasks.json")
	deletedPath := filepath.Join(dir, "deleted_tasks.json")

	legacyTasks := []*model.Task{
		{
			ID:        "LEGACY-1",
			Title:     "Legacy task from JSON",
			Status:    model.StatusFinished,
			Engine:    "claude",
			CreatedAt: time.Now().Add(-time.Hour),
			UpdatedAt: time.Now().Add(-time.Minute),
		},
		{
			ID:        "TOMB-1",
			Title:     "Should stay deleted",
			Status:    model.StatusFailed,
			CreatedAt: time.Now().Add(-2 * time.Hour),
			UpdatedAt: time.Now().Add(-2 * time.Hour),
		},
	}
	rawTasks, _ := json.Marshal(legacyTasks)
	if err := os.WriteFile(jsonPath, rawTasks, 0644); err != nil {
		t.Fatal(err)
	}
	rawDel, _ := json.Marshal(map[string]int64{"TOMB-1": time.Now().Unix()})
	if err := os.WriteFile(deletedPath, rawDel, 0644); err != nil {
		t.Fatal(err)
	}

	s1 := NewLocalStore(jsonPath)
	if err := s1.Load(); err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, err := s1.GetTask("LEGACY-1"); err != nil {
		t.Fatalf("expected LEGACY-1 migrated from JSON: %v", err)
	}
	if !s1.IsTaskDeleted("TOMB-1") {
		t.Fatalf("expected TOMB-1 tombstone preserved")
	}
	if _, err := os.Stat(filepath.Join(dir, "tasks.db")); err != nil {
		t.Fatalf("expected SQLite file tasks.db created: %v", err)
	}
	_ = s1.Close()

	// Remove legacy JSON files to prove reload comes from SQLite
	_ = os.Remove(jsonPath)
	_ = os.Remove(deletedPath)

	s2 := NewLocalStore(jsonPath)
	defer s2.Close()
	if err := s2.Load(); err != nil {
		t.Fatalf("s2.Load failed: %v", err)
	}
	got, err := s2.GetTask("LEGACY-1")
	if err != nil {
		t.Fatalf("expected LEGACY-1 reloaded from SQLite: %v", err)
	}
	if got.Engine != "claude" {
		t.Fatalf("got.Engine = %q, want claude", got.Engine)
	}
	if !s2.IsTaskDeleted("TOMB-1") {
		t.Fatalf("expected TOMB-1 tombstone reloaded from SQLite")
	}
}
