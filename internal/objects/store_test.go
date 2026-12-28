package objects

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compress(t *testing.T, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, err := zw.Write(content)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// 読むときに壊れていると言うものを、保存するときに無事だと言うと、直せないまま残る。
func Test_Store_BrokenFile(t *testing.T) {
	obj := NewBlob([]byte("hello"))
	good := compress(t, obj.Data)
	badChecksum := bytes.Clone(good)
	badChecksum[len(badChecksum)-1] ^= 1
	tests := []struct {
		name string
		file []byte
	}{
		{"空", nil},
		{"圧縮されていない", obj.Data},
		{"途中で切れている", good[:len(good)-6]},
		{"チェックサムがない", good[:len(good)-4]},
		{"チェックサムが違う", badChecksum},
		{"後ろに余計なデータがある", append(bytes.Clone(good), 'x')},
		{"後ろに別のデータが続く", append(bytes.Clone(good), good...)},
		{"ヘッダーがない", compress(t, []byte("hello"))},
		{"ヘッダーが長すぎる", compress(t, bytes.Repeat([]byte("x"), 1<<20))},
		{"知らない種類", compress(t, []byte("\x1b[31m 5\x00hello"))},
		{"長さがない", compress(t, []byte("blob\x00hello"))},
		{"長さが数でない", compress(t, []byte("blob x\x00hello"))},
		{"長さに符号がある", compress(t, []byte("blob +5\x00hello"))},
		{"長さが負", compress(t, []byte("blob -1\x00hello"))},
		{"長さが0で始まる", compress(t, []byte("blob 05\x00hello"))},
		{"長さが大きすぎる", compress(t, []byte("blob 9223372036854775807\x00hello"))},
		{"長さより短い", compress(t, []byte("blob 6\x00hello"))},
		{"長さより長い", compress(t, []byte("blob 4\x00hello"))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := NewStore(t.TempDir())
			require.NoError(t, s.Write(obj))
			require.NoError(t, os.Remove(s.path(obj.Hash)))
			require.NoError(t, os.WriteFile(s.path(obj.Hash), tt.file, 0o444))

			_, err := s.ReadUnverified(obj.Hash)
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "\x1b", "端末の制御文字をそのまま出さない")
			require.NoError(t, s.Write(obj))
			got, err := s.ReadVerified(obj.Hash)
			require.NoError(t, err)
			assert.Equal(t, obj, got, "保存し直すと直る")
		})
	}
}

// 小さなファイルでも、展開すると巨大になることがある。
func Test_Store_StopsAtDeclaredSize(t *testing.T) {
	const size = 50 << 20
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, err := zw.Write([]byte("blob 5\x00"))
	require.NoError(t, err)
	chunk := make([]byte, 1<<20)
	for range size / len(chunk) {
		_, err := zw.Write(chunk)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	s := NewStore(t.TempDir())
	h := hash.Hash([]byte("x"))
	require.NoError(t, os.MkdirAll(filepath.Dir(s.path(h)), 0o755))
	require.NoError(t, os.WriteFile(s.path(h), buf.Bytes(), 0o444))

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = s.ReadUnverified(h)
	runtime.ReadMemStats(&after)
	assert.Error(t, err)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(10<<20), "ヘッダーの長さより先は展開しない")
}

func Test_FindByPrefix(t *testing.T) {
	s := NewStore(t.TempDir())
	names := []string{"ab11" + strings.Repeat("0", 36), "ab12" + strings.Repeat("0", 36), "ac11" + strings.Repeat("0", 36)}
	for _, name := range names {
		h, err := hash.Parse(name)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(s.path(h)), 0o755))
		require.NoError(t, os.WriteFile(s.path(h), nil, 0o444))
	}
	require.NoError(t, os.WriteFile(filepath.Join(s.dir, "ab", ".tmp-1"), nil, 0o444))

	for prefix, want := range map[string][]string{
		"ab": names[:2], "ab1": names[:2], "ab11": names[:1], "ab12": names[1:2], names[2]: names[2:], "ab13": nil, "ff": nil,
	} {
		found, err := s.FindByPrefix(prefix)
		require.NoError(t, err)
		var got []string
		for _, h := range found {
			got = append(got, h.String())
		}
		assert.Equal(t, want, got, prefix)
	}
	_, err := s.FindByPrefix("a")
	assert.Error(t, err)
}

// 受け取った小さなファイルに、改行だけの巨大なメッセージが入っていることがある。
func Test_Commit_MessageOfNewlines(t *testing.T) {
	const size = 20 << 20
	commit := &Commit{Message: strings.Repeat("\n", size)}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	assert.Empty(t, commit.Subject())
	for range commit.MessageLines() {
		t.Fatal("空行しかない")
	}
	runtime.ReadMemStats(&after)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(size), "行ごとにメモリを使わない")
}

func Test_ParseTree_ManyEntries(t *testing.T) {
	var buf bytes.Buffer
	h := hash.Hash([]byte("x"))
	const count = 200_000
	for i := range count {
		fmt.Fprintf(&buf, "100644 %07d\x00%s", i, h.Bytes())
	}
	start := time.Now()
	tree, err := ParseTree(buf.Bytes())
	require.NoError(t, err)
	assert.Len(t, tree.Entries, count)
	assert.Less(t, time.Since(start), 5*time.Second, "項目の数に比例する時間で終わる")
}
