package refs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T) (first, second hash.SHA1) {
	t.Helper()
	t.Chdir(t.TempDir())
	require.NoError(t, os.MkdirAll(".pit/refs/heads", 0o755))
	require.NoError(t, os.WriteFile(".pit/HEAD", []byte("ref: refs/heads/main\n"), 0o644))
	a, b := objects.NewBlob([]byte("a")), objects.NewBlob([]byte("b"))
	_, err := objects.Write(a)
	require.NoError(t, err)
	_, err = objects.Write(b)
	require.NoError(t, err)
	return a.Hash, b.Hash
}

func Test_UpdateAndRead(t *testing.T) {
	first, second := setup(t)

	_, err := Read("HEAD")
	assert.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, Update("refs/heads/main", first))
	got, err := Read("HEAD")
	require.NoError(t, err)
	assert.Equal(t, first, got)

	// HEAD を更新すると、HEAD ではなくブランチが動く
	require.NoError(t, Update("HEAD", second))
	got, err = Read("refs/heads/main")
	require.NoError(t, err)
	assert.Equal(t, second, got)
	data, err := os.ReadFile(".pit/HEAD")
	require.NoError(t, err)
	assert.Equal(t, "ref: refs/heads/main\n", string(data))
}

func Test_DetachedHead(t *testing.T) {
	first, second := setup(t)
	require.NoError(t, os.WriteFile(".pit/HEAD", []byte(first.String()+"\n"), 0o644))

	require.NoError(t, Update("HEAD", second))
	got, err := Read("HEAD")
	require.NoError(t, err)
	assert.Equal(t, second, got)
	_, err = Read("refs/heads/main")
	assert.ErrorIs(t, err, ErrNotFound)
}

func Test_Update_RejectsInvalidNames(t *testing.T) {
	first, _ := setup(t)
	names := []string{
		"", "main", "refs", "refs/", "config", "../outside", "refs/../config", "refs/heads/../../HEAD",
		"refs/heads/", "refs//heads", "refs/heads/.hidden", "refs/heads/a.lock", "refs/heads/a b",
		"refs/heads/a\nb", "refs/heads/a..b", "/refs/heads/a", "refs/heads/a.",
	}
	for _, name := range names {
		assert.Error(t, Update(name, first), "%q", name)
	}
	_, err := os.Stat(filepath.Join("..", "outside"))
	assert.True(t, os.IsNotExist(err))
}

func Test_Resolve(t *testing.T) {
	first, second := setup(t)
	require.NoError(t, Update("refs/heads/main", first))
	require.NoError(t, Update("refs/heads/topic/a", second))
	require.NoError(t, Update("refs/tags/v1", second))
	unknown := "0123456789012345678901234567890123456789"

	tests := []struct {
		rev  string
		want string
	}{
		{"HEAD", first.String()},
		{"main", first.String()},
		{"heads/main", first.String()},
		{"refs/heads/main", first.String()},
		{"topic/a", second.String()},
		{"v1", second.String()},
		{first.String(), first.String()},
		{first.Short(7), first.String()},
		{unknown, unknown},
	}
	for _, tt := range tests {
		got, err := Resolve(tt.rev)
		if assert.NoError(t, err, tt.rev) {
			assert.Equal(t, tt.want, got.String(), tt.rev)
		}
	}

	for _, rev := range []string{"", "nothing", "heads", "topic", "main/x", "../HEAD", first.Short(3), "0123456"} {
		_, err := Resolve(rev)
		assert.Error(t, err, "%q", rev)
	}
}

func Test_Resolve_AmbiguousShortHash(t *testing.T) {
	first, _ := setup(t)
	// 先頭7桁が同じ名前のファイルを隣に置く
	twin := first.String()[:39] + "0"
	if twin == first.String() {
		twin = first.String()[:39] + "1"
	}
	require.NoError(t, os.WriteFile(filepath.Join(".pit/objects", twin[:2], twin[2:]), nil, 0o644))

	_, err := Resolve(first.Short(7))
	assert.ErrorContains(t, err, "ambiguous")
}

// 壊れた参照を「ない」と取り違えると、履歴が最初から作り直されてしまう。
func Test_Resolve_BrokenRefIsAnError(t *testing.T) {
	setup(t)
	require.NoError(t, os.WriteFile(".pit/refs/heads/main", nil, 0o644))

	_, err := Resolve("main")
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNotFound)
	assert.ErrorContains(t, err, "broken")
}
