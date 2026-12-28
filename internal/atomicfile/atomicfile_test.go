package atomicfile

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Write(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "file")

	require.NoError(t, Write(path, []byte("old"), 0o444))
	require.NoError(t, Write(path, []byte("new"), 0o666), "読み取り専用のファイルも置き換えられる")

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new", string(got))

	// 権限は os.WriteFile と同じく umask に従う
	plain := filepath.Join(dir, "plain")
	require.NoError(t, os.WriteFile(plain, nil, 0o666))
	want, err := os.Stat(plain)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, want.Mode(), info.Mode())
}

// 上書きだと、途中で落ちたときに元の内容が壊れる。
func Test_Write_DoesNotTouchOldFile(t *testing.T) {
	dir := t.TempDir()
	path, old := filepath.Join(dir, "file"), filepath.Join(dir, "old")
	require.NoError(t, Write(path, []byte("old"), 0o666))
	require.NoError(t, os.Link(path, old))
	require.NoError(t, Write(path, []byte("new"), 0o666))

	got, err := os.ReadFile(old)
	require.NoError(t, err)
	assert.Equal(t, "old", string(got))
}

func Test_Write_FailureLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "child"), 0o755))

	// 空でないディレクトリには名前を変えられない
	require.Error(t, Write(target, []byte("x"), 0o644))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
}
