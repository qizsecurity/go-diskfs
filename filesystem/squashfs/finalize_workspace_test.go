package squashfs_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diskfs/go-diskfs/backend"
	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/squashfs"
)

// workspaceDirs lists the working directories squashfs.Create made in dir.
func workspaceDirs(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "diskfs_squashfs") {
			out = append(out, e.Name())
		}
	}
	return out
}

// newWorkspaceFS makes a SquashFS in a private temp directory, so the only entries it can hold are the ones Create makes.
// The image file is kept outside it. It returns the filesystem, the image backend and that directory.
func newWorkspaceFS(t *testing.T) (*squashfs.FileSystem, backend.Storage, string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "image.sqs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	tmp := t.TempDir()
	// os.TempDir reads TMPDIR on unix and TMP, TEMP on Windows.
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, tmp)
	}
	b := file.New(f, false)
	fs, err := squashfs.Create(b, 0, 0, 0)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	fh, err := fs.OpenFile("a.txt", os.O_CREATE|os.O_RDWR)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	if _, err := fh.Write([]byte("content\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := fh.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
	return fs, b, tmp
}

// Control: Create makes one working directory, and Close of a filesystem that was not finalized removes it.
func TestCloseRemovesTheWorkspaceOfAnUnfinalizedFilesystem(t *testing.T) {
	fs, _, tmp := newWorkspaceFS(t)
	if got := workspaceDirs(t, tmp); len(got) != 1 || filepath.Join(tmp, got[0]) != fs.Workspace() {
		t.Fatalf("after Create: want exactly the workspace %q, got %v", fs.Workspace(), got)
	}
	if err := fs.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := workspaceDirs(t, tmp); len(got) != 0 {
		t.Errorf("after Close: working directories left: %v", got)
	}
}

// Finalize writes the image and the working directory has no use after it: Create, Finalize and Close leave none.
// The finalized image still reads back.
func TestFinalizeRemovesTheWorkspace(t *testing.T) {
	fs, b, tmp := newWorkspaceFS(t)
	if got := workspaceDirs(t, tmp); len(got) != 1 {
		t.Fatalf("after Create: want one working directory, got %v", got)
	}
	if err := fs.Finalize(squashfs.FinalizeOptions{}); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if got := workspaceDirs(t, tmp); len(got) != 0 {
		t.Errorf("after Finalize: working directories left: %v", got)
	}
	if err := fs.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := workspaceDirs(t, tmp); len(got) != 0 {
		t.Errorf("after Close: working directories left: %v", got)
	}

	// control: the image is whole after the directory went
	fs2, err := squashfs.Read(b, 0, 0, 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	fh, err := fs2.OpenFile("a.txt", os.O_RDONLY)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	defer fh.Close()
	data, err := io.ReadAll(fh)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "content\n" {
		t.Errorf("read back %q, want %q", data, "content\n")
	}
}
