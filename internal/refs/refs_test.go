package refs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setup(t *testing.T) (s *Store, first, second hash.SHA1) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "refs/heads"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o644))
	store := objects.NewStore(filepath.Join(dir, "objects"))
	a, b := objects.NewBlob([]byte("a")), objects.NewBlob([]byte("b"))
	require.NoError(t, store.Write(a))
	require.NoError(t, store.Write(b))
	return NewStore(dir, store), a.Hash, b.Hash
}

func Test_UpdateAndRead(t *testing.T) {
	s, first, second := setup(t)

	_, err := s.Read("HEAD")
	assert.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, s.Update("refs/heads/main", first))
	got, err := s.Read("HEAD")
	require.NoError(t, err)
	assert.Equal(t, first, got)

	// HEAD を更新すると、HEAD ではなくブランチが動く
	require.NoError(t, s.Update("HEAD", second))
	got, err = s.Read("refs/heads/main")
	require.NoError(t, err)
	assert.Equal(t, second, got)
	data, err := os.ReadFile(filepath.Join(s.dir, "HEAD"))
	require.NoError(t, err)
	assert.Equal(t, "ref: refs/heads/main\n", string(data))
}

func Test_DetachedHead(t *testing.T) {
	s, first, second := setup(t)
	require.NoError(t, os.WriteFile(filepath.Join(s.dir, "HEAD"), []byte(first.String()+"\n"), 0o644))

	require.NoError(t, s.Update("HEAD", second))
	got, err := s.Read("HEAD")
	require.NoError(t, err)
	assert.Equal(t, second, got)
	_, err = s.Read("refs/heads/main")
	assert.ErrorIs(t, err, ErrNotFound)
}

func Test_Update_RejectsInvalidNames(t *testing.T) {
	s, first, _ := setup(t)
	names := []string{
		"", "main", "refs", "refs/", "config", "../outside", "refs/../config", "refs/heads/../../HEAD",
		"refs/heads/", "refs//heads", "refs/heads/.hidden", "refs/heads/a.lock", "refs/heads/a b",
		"refs/heads/a\nb", "refs/heads/a..b", "/refs/heads/a", "refs/heads/a.",
		"heads/main", "refs/heads/a@{0}", "refs/heads/a~1", "refs/heads/a^", "refs/heads/a:b", "refs/heads/a?",
		"refs/heads/*", "refs/heads/[a]", `refs/heads/a\b`, "refs/heads/a\x7f", "refs/heads//a", "refs/heads/a/",
	}
	for _, name := range names {
		assert.Error(t, s.Update(name, first), "%q", name)
	}
	_, err := os.Stat(filepath.Join(s.dir, "..", "outside"))
	assert.True(t, os.IsNotExist(err))
}

func Test_Resolve(t *testing.T) {
	s, first, second := setup(t)
	require.NoError(t, s.Update("refs/heads/main", first))
	require.NoError(t, s.Update("refs/heads/topic/a", second))
	require.NoError(t, s.Update("refs/tags/v1", second))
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
		got, err := s.Resolve(tt.rev)
		if assert.NoError(t, err, tt.rev) {
			assert.Equal(t, tt.want, got.String(), tt.rev)
		}
	}

	for _, rev := range []string{"", "nothing", "heads", "topic", "main/x", "../HEAD", first.Short(3), "0123456"} {
		_, err := s.Resolve(rev)
		assert.Error(t, err, "%q", rev)
	}
}

// 同じ名前がいくつかの意味を持つときの優先順は、git と同じにする。
func Test_Resolve_Precedence(t *testing.T) {
	s, first, second := setup(t)
	require.NoError(t, s.Update("refs/heads/same", first))
	require.NoError(t, s.Update("refs/tags/same", second))
	require.NoError(t, s.Update("refs/tags/heads/same", second))
	require.NoError(t, s.Update("refs/tags/refs/heads/same", second))
	require.NoError(t, s.Update("refs/refs/heads/same", second))
	require.NoError(t, s.Update("refs/HEAD", second))
	require.NoError(t, s.Update("refs/heads/main", first))
	require.NoError(t, s.Update("refs/heads/HEAD", second))
	require.NoError(t, s.Update("refs/heads/"+first.Short(7), second))
	require.NoError(t, s.Update("refs/heads/"+first.String(), second))

	for rev, want := range map[string]hash.SHA1{
		"same":                           second, // ブランチよりタグ
		"heads/same":                     first,  // refs/ を補うのが、refs/tags/ を補うより先
		"refs/heads/same":                first,  // そのままの名前が最初
		"HEAD":                           first,
		first.Short(7):                   second, // 短縮ハッシュより参照
		first.String():                   first,  // 参照より完全なハッシュ
		strings.ToUpper(first.Short(8)):  first,
		strings.ToUpper(first.String()):  first,
		strings.ToUpper(second.Short(4)): second,
	} {
		got, err := s.Resolve(rev)
		if assert.NoError(t, err, rev) {
			assert.Equal(t, want, got, rev)
		}
	}
}

// 上書きだと、途中で落ちたときに半分だけの参照が残る。
func Test_Update_ReplacesTheFile(t *testing.T) {
	s, first, second := setup(t)
	require.NoError(t, s.Update("refs/heads/main", first))
	old := filepath.Join(t.TempDir(), "old")
	require.NoError(t, os.Link(s.path("refs/heads/main"), old))

	require.NoError(t, s.Update("refs/heads/main", second))
	data, err := os.ReadFile(old)
	require.NoError(t, err)
	assert.Equal(t, first.String()+"\n", string(data), "元のファイルには書き込まない")
}

func Test_Resolve_AmbiguousShortHash(t *testing.T) {
	s, first, _ := setup(t)
	// 先頭7桁が同じ名前のファイルを隣に置く
	twin := first.String()[:39] + "0"
	if twin == first.String() {
		twin = first.String()[:39] + "1"
	}
	require.NoError(t, os.WriteFile(filepath.Join(s.dir, "objects", twin[:2], twin[2:]), nil, 0o644))

	_, err := s.Resolve(first.Short(7))
	assert.ErrorContains(t, err, "ambiguous")
}

// 壊れた参照を「ない」と取り違えると、履歴が最初から作り直されてしまう。
func Test_Resolve_BrokenRefIsAnError(t *testing.T) {
	s, _, _ := setup(t)
	require.NoError(t, os.WriteFile(filepath.Join(s.dir, "refs/heads/main"), nil, 0o644))

	_, err := s.Resolve("main")
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNotFound)
	assert.ErrorContains(t, err, "broken")
}
