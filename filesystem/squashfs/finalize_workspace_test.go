package squashfs_test

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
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

// A directory without write permission (Chmod 0o555, as /proc or /sys are in a root image) cannot be emptied by a user that is not root.
// The image is whole when Finalize reaches the removal, so Finalize still returns nil: the removal is best effort, as in iso9660's Finalize.
func TestFinalizeWithAReadOnlyDirectoryStillSucceeds(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a user that a directory mode can stop")
	}
	fs, b, tmp := newWorkspaceFS(t)
	if err := fs.Mkdir("d"); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	fh, err := fs.OpenFile("d/x", os.O_CREATE|os.O_RDWR)
	if err != nil {
		t.Fatalf("OpenFile: %v", err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fs.Chmod("d", 0o555); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	// let the test's own temp directory be removed whatever Finalize does
	t.Cleanup(func() {
		for _, d := range workspaceDirs(t, tmp) {
			_ = os.Chmod(filepath.Join(tmp, d, "d"), 0o755)
		}
	})
	if err := fs.Finalize(squashfs.FinalizeOptions{}); err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	// control: the image is whole
	fs2, err := squashfs.Read(b, 0, 0, 0)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if _, err := fs2.OpenFile("d/x", os.O_RDONLY); err != nil {
		t.Errorf("OpenFile d/x: %v", err)
	}
}
