package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ciao1019/ArcMD/internal/trashbin"
	"github.com/Ciao1019/ArcMD/internal/vault"
)

// noBinTrash answers the system trash like mygo does on Windows for a space
// on a WSL share (\\wsl.localhost\Ubuntu\...): there is no recycle bin there,
// and mygo refuses rather than let Windows delete the file for good.
func noBinTrash(p string) error {
	return fmt.Errorf("mygo: cannot move %s to the recycle bin: it would be deleted permanently", p)
}

// A delete in a space the system has no recycle bin for still works: the copy
// in Recently Deleted is the trash, so Undo and restoring bring the file back.
func TestTrashOnVolumeWithoutRecycleBin(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	was, err := vault.Read(sp.Root, rel)
	if err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if strings.Contains(texts, "移到废纸篓失败") {
		t.Fatalf("the delete failed: %q", texts)
	}
	if !tt.HasText("已移到废纸篓") {
		t.Fatalf("no toast: %q", texts)
	}
	if _, err := os.Lstat(filepath.Join(sp.Root, filepath.FromSlash(rel))); !os.IsNotExist(err) {
		t.Fatalf("the file is still in the space: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, err := vault.Read(sp.Root, rel); err != nil || got != was {
		t.Fatalf("undo did not put it back: %q, %v", got, err)
	}
}

// Without a copy in Recently Deleted the file stays: a volume with no
// recycle bin must not delete it for good.
func TestTrashOnVolumeWithoutRecycleBinKeepsFileWithoutCopy(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "录像.bin"
	full := filepath.Join(sp.Root, rel)
	if err := os.WriteFile(full, []byte("small\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(full, trashbin.MaxSize+1); err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if !strings.Contains(texts, "移到废纸篓失败") || !strings.Contains(texts, "「录像.bin」所在的位置没有系统废纸篓") {
		t.Fatalf("the reason was not told: %q", texts)
	}
	if _, err := os.Lstat(full); err != nil {
		t.Fatalf("a file with no copy was deleted: %v", err)
	}
	if items, _ := a.bin.List(time.Now()); len(items) != 0 {
		t.Fatalf("Recently Deleted: %+v", items)
	}
}

// Windows removes a file for good when the recycle bin is turned off or too
// small, then reports the error. The copy in Recently Deleted is then all
// that is left, so it stays and the delete counts as done.
func TestTrashWhenWindowsDeletesInsteadOfRecycling(t *testing.T) {
	a, tt := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "Journal/Ideas.md"
	full := filepath.Join(sp.Root, filepath.FromSlash(rel))
	a.trashFile = func(p string) error {
		_ = os.RemoveAll(p)
		return fmt.Errorf("mygo: cannot move %s to the recycle bin: Windows deleted it permanently", p)
	}
	settle(tt)

	a.trash(rel)
	tt.Frame()

	texts := strings.Join(tt.Texts(), "|")
	if strings.Contains(texts, "移到废纸篓失败") || !tt.HasText("已移到废纸篓") {
		t.Fatalf("toast %q", texts)
	}
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		t.Fatalf("the file is still there: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
}

// The plugin path keeps a synced file the same way when there is no recycle bin.
func TestPluginTrashOnVolumeWithoutRecycleBin(t *testing.T) {
	a, _ := newTestApp(t)
	sp := a.state.ActiveSpace()
	const rel = "同步删除说明.md"
	full := filepath.Join(sp.Root, rel)
	if err := os.WriteFile(full, []byte("# 说明\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.trashFile = noBinTrash
	if err := a.trashPluginFile(sp.ID, sp.Name, sp.Root, rel); err != nil {
		t.Fatalf("plugin trash failed: %v", err)
	}
	if _, err := os.Lstat(full); !os.IsNotExist(err) {
		t.Fatalf("the synced file is still there: %v", err)
	}
	items, err := a.bin.List(time.Now())
	if err != nil || len(items) != 1 || items[0].Path != rel {
		t.Fatalf("Recently Deleted: %+v, %v", items, err)
	}
}

func TestSystemTrashUnavailable(t *testing.T) {
	for err, want := range map[error]bool{
		nil: false,
		errors.New("mygo: cannot move \\\\wsl.localhost\\Ubuntu\\a.md to the recycle bin: it would be deleted permanently"): true,
		errors.New("mygo: cannot move C:\\a.md to the recycle bin: Windows deleted it permanently"):                         true,
		errors.New("mygo: cannot move C:\\a.md to the recycle bin: it is larger than the recycle bin (16 MB)"):              true,
		errors.New("recycle bin: refusing to trash network UNC path"):                                                       true,
		errors.New("mygo: cannot move C:\\a.md to the recycle bin: The system cannot find the file specified."):             false,
		errors.New("busy"): false,
	} {
		if got := systemTrashUnavailable(err); got != want {
			t.Errorf("systemTrashUnavailable(%v) = %v, want %v", err, got, want)
		}
	}
}
