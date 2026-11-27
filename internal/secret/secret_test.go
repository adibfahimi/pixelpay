package secret

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret")

	if err := os.WriteFile(path, []byte("hunter2\n"), 0o600); err != nil {
		t.Fatalf("failed to write secret: %v", err)
	}

	value, err := ReadFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if value != "hunter2" {
		t.Fatalf("value = %q, want hunter2", value)
	}
}

func TestReadFileRejectsOpenPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")

	if err := os.WriteFile(path, []byte("hunter2"), 0o644); err != nil {
		t.Fatalf("failed to write secret: %v", err)
	}

	if _, err := ReadFile(path); err == nil {
		t.Fatal("expected open permissions to be rejected")
	}
}

func TestReadFileRejectsEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")

	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatalf("failed to write secret: %v", err)
	}

	if _, err := ReadFile(path); err == nil {
		t.Fatal("expected empty secret file to be rejected")
	}
}

func TestReadFileRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	link := filepath.Join(dir, "link")

	if err := os.WriteFile(target, []byte("hunter2"), 0o600); err != nil {
		t.Fatalf("failed to write target: %v", err)
	}

	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("failed to create symlink: %v", err)
	}

	if _, err := ReadFile(link); err == nil {
		t.Fatal("expected symlink to be rejected")
	}
}
