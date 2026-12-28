//go:build unix

package worktree

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/pkg/hash"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func readTree(t *testing.T, store *objects.Store, h hash.SHA1) *objects.Tree {
	t.Helper()
	obj, err := store.ReadVerified(h)
	require.NoError(t, err)
	tree, err := objects.ParseTree(obj.Content())
	require.NoError(t, err)
	return tree
}

func Test_ReadFile_Mode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	write(t, path, "hello")
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	// git は、持ち主の実行権限だけを見る
	for perm, want := range map[os.FileMode]objects.ObjectMode{
		0o644: objects.ModeFile,
		0o611: objects.ModeFile,
		0o755: objects.ModeExecutable,
		0o700: objects.ModeExecutable,
	} {
		require.NoError(t, os.Chmod(path, perm))
		content, mode, ok, err := ReadFile(root, "f")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "hello", string(content))
		assert.Equal(t, want, mode, "%o", perm)
	}
}

func Test_ReadFile_DirectoryIsAnError(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	require.NoError(t, root.Mkdir("d", 0o755))
	_, _, _, err = ReadFile(root, "d")
	assert.Error(t, err, "黙って飛ばすと、中のファイルが記録から抜ける")
}

func Test_WriteTree_SkipsWhatGitDoesNotRecord(t *testing.T) {
	dir := t.TempDir()
	store := objects.NewStore(t.TempDir())
	write(t, filepath.Join(dir, "sub", "a.txt"), "hello")
	want, err := WriteTree(store, dir)
	require.NoError(t, err)

	write(t, filepath.Join(dir, "sub", ".git", "config"), "x")
	write(t, filepath.Join(dir, "sub", ".pit", "config"), "x")
	require.NoError(t, syscall.Mkfifo(filepath.Join(dir, "sub", "fifo"), 0o644))
	got, err := WriteTree(store, dir)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

// pauseAt は、内容が content のファイルを保存するところで WriteTree を止める準備をする。
// 返す関数は、WriteTree を動かし、止まっている間に change を呼んでから、最後まで進める。
func pauseAt(t *testing.T, objectDir, content string) func(store *objects.Store, dir string, change func()) hash.SHA1 {
	t.Helper()
	// 保存先を名前付きパイプにしておくと、WriteTree はそれを開いたところで、
	// こちらが反対側を閉じるまで止まる
	name := objects.NewBlob([]byte(content)).Hash.String()
	pipe := filepath.Join(objectDir, name[:2], name[2:])
	require.NoError(t, os.MkdirAll(filepath.Dir(pipe), 0o755))
	require.NoError(t, syscall.Mkfifo(pipe, 0o644))

	return func(store *objects.Store, dir string, change func()) hash.SHA1 {
		t.Helper()
		type result struct {
			hash hash.SHA1
			err  error
		}
		done := make(chan result, 1)
		go func() {
			h, err := WriteTree(store, dir)
			done <- result{h, err}
		}()
		w, err := os.OpenFile(pipe, os.O_WRONLY, 0)
		require.NoError(t, err)
		change()
		require.NoError(t, w.Close())
		got := <-done
		require.NoError(t, got.err)
		return got.hash
	}
}

// 一覧を読んだあとで、順番が来る前にファイルが別の種類に入れ替わっても、
// 黙って記録から抜けたり、リンクの先を取り込んだりしない。
func Test_WriteTree_FileTypeChangesWhileSaving(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	objectDir := t.TempDir()
	store := objects.NewStore(objectDir)
	write(t, filepath.Join(outside, "secret"), "リポジトリの外")
	write(t, filepath.Join(dir, "a"), "最初に処理される")
	write(t, filepath.Join(dir, "file-to-dir"), "old")
	write(t, filepath.Join(dir, "dir-to-link", "in"), "old")
	resume := pauseAt(t, objectDir, "最初に処理される")

	h := resume(store, dir, func() {
		require.NoError(t, os.Remove(filepath.Join(dir, "file-to-dir")))
		write(t, filepath.Join(dir, "file-to-dir", "data"), "new")
		require.NoError(t, os.RemoveAll(filepath.Join(dir, "dir-to-link")))
		require.NoError(t, os.Symlink(outside, filepath.Join(dir, "dir-to-link")))
	})
	tree := readTree(t, store, h)
	changed, ok := tree.FindEntry("file-to-dir")
	require.True(t, ok)
	assert.Equal(t, objects.ModeDir, changed.Mode)
	_, ok = readTree(t, store, changed.Hash).FindEntry("data")
	assert.True(t, ok)
	link, ok := tree.FindEntry("dir-to-link")
	require.True(t, ok)
	assert.Equal(t, objects.ModeSymlink, link.Mode)
}

// 中を処理している途中でディレクトリがリンクに入れ替わっても、リンクの先を取り込まない。
func Test_WriteTree_DirectoryIsReplacedWhileInside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	objectDir := t.TempDir()
	store := objects.NewStore(objectDir)
	write(t, filepath.Join(outside, "sub", "secret"), "リポジトリの外")
	write(t, filepath.Join(dir, "m", "a"), "最初に処理される")
	write(t, filepath.Join(dir, "m", "sub", "in"), "元の内容")
	want, err := WriteTree(objects.NewStore(t.TempDir()), dir)
	require.NoError(t, err)
	resume := pauseAt(t, objectDir, "最初に処理される")

	got := resume(store, dir, func() {
		require.NoError(t, os.Rename(filepath.Join(dir, "m"), filepath.Join(t.TempDir(), "moved")))
		require.NoError(t, os.Symlink(outside, filepath.Join(dir, "m")))
	})
	assert.Equal(t, want, got, "開いたときのディレクトリを最後まで読む")
}
