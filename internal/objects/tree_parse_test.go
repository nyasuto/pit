package objects

import (
	"strings"
	"testing"

	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ParseTree_RoundTrip(t *testing.T) {
	h := hash.Hash([]byte("x"))
	tree := NewTree()
	require.NoError(t, tree.AddEntry(TreeEntry{Name: "空白 1.md", Hash: h, Mode: ModeFile}))
	require.NoError(t, tree.AddEntry(TreeEntry{Name: "写真", Hash: h, Mode: ModeDir}))
	obj := tree.Serialize()

	got, err := ParseTree(obj.Content())
	require.NoError(t, err)
	assert.Equal(t, tree.Entries, got.Entries)

	empty := NewTree().Serialize()
	got, err = ParseTree(empty.Content())
	require.NoError(t, err)
	assert.Empty(t, got.Entries)
}

// 古い git が作ったモードでも、読んで書き戻したときに並び順が変わらない。
func Test_ParseTree_RoundTrip_OldModes(t *testing.T) {
	h := strings.Repeat("h", 20)
	content := "100644 a.txt\x00" + h + "40755 a\x00" + h + "100664 a0\x00" + h
	tree, err := ParseTree([]byte(content))
	require.NoError(t, err)
	obj := tree.Serialize()
	assert.Equal(t, content, string(obj.Content()))
}

func Test_ParseTree_Errors(t *testing.T) {
	h := strings.Repeat("h", 20)
	tests := []struct {
		name    string
		content string
	}{
		{"モードがない", "100644"},
		{"モードが8進数でない", "10x644 a\x00" + h},
		{"名前が終わらない", "100644 a"},
		{"ハッシュが短い", "100644 a\x00" + h[:19]},
		{"2件目が途中で切れている", "100644 a\x00" + h + "100644 b\x00"},
		{"同じ名前が2つ", "100644 a\x00" + h + "100644 a\x00" + h},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseTree([]byte(tt.content))
			assert.Error(t, err)
		})
	}
}
