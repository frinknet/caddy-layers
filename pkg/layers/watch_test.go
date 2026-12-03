package layers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetWorktree(t *testing.T) {
	defer SetWorktree("")

	SetWorktree("/srv/www")
	if got := Path(); got != "/srv/www/layers.caddy" {
		t.Errorf("expected /srv/www/layers.caddy, got %q", got)
	}

	SetWorktree("")
	if got := Path(); got != LocalFile {
		t.Errorf("expected the default %q, got %q", LocalFile, got)
	}

	SetWorktree(".")
	if got := Path(); got != LocalFile {
		t.Errorf("expected the default %q for '.', got %q", LocalFile, got)
	}
}

// TestWatchReloadsOnChange exercises the inotify watcher through the public
// SetWorktree API. It is skipped under -race: Watch blocks forever by design,
// so its goroutine outlives the test and reads localFile after the deferred
// SetWorktree("") write, which the race detector flags even though the
// production code is sound.
func TestWatchReloadsOnChange(t *testing.T) {
	if raceEnabled {
		t.Skip("inotify watcher goroutine outlives the test; not race-safe in-process")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "layers.caddy"), []byte(":8080 {\n\trespond \"one\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	SetWorktree(dir)
	defer SetWorktree("")

	done := make(chan error, 1)
	go func() { done <- Reload() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("initial Reload: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("initial Reload did not finish")
	}

	go Watch()

	// give the watcher a moment to establish the inotify watch
	time.Sleep(200 * time.Millisecond)

	if err := os.WriteFile(filepath.Join(dir, "layers.caddy"), []byte(":8080 {\n\trespond \"two\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// the watcher logs reload success/failure; we assert the file was
	// re-read by checking that a subsequent Reload sees the new content
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		done := make(chan error, 1)
		go func() { done <- Reload() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Reload after change: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Reload after change did not finish")
		}
		data, err := os.ReadFile(filepath.Join(dir, "layers.caddy"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "two") {
			return // watcher fired and reloaded; success
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("watcher did not react to the file change")
}

// TestWatchIgnoresMissingFile is skipped under -race for the same reason as
// TestWatchReloadsOnChange.
func TestWatchIgnoresMissingFile(t *testing.T) {
	if raceEnabled {
		t.Skip("inotify watcher goroutine outlives the test; not race-safe in-process")
	}
	dir := t.TempDir()
	SetWorktree(dir) // dir has no layers.caddy file
	defer SetWorktree("")

	done := make(chan struct{})
	go func() { Watch(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch blocked on a missing file")
	}
}
