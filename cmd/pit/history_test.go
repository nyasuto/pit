package main

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newspaper は、記事を1本ずつ書き足して2回コミットしたリポジトリを作る。
func newspaper(t *testing.T) (r *repo, first, second string) {
	t.Helper()
	r = newRepo(t)
	r.env = []string{"PIT_AUTHOR_NAME=マチ新聞", "PIT_AUTHOR_EMAIL=news@machi.test", "TZ=Asia/Tokyo"}

	r.write("articles/1.md", "開店\n")
	first = r.ok("commit-tree", r.ok("write-tree"), "-m", "よろず商店が開店")
	r.ok("update-ref", "refs/heads/main", first)

	r.write("articles/2.md", "復旧\n")
	parent := r.ok("rev-parse", "refs/heads/main")
	second = r.ok("commit-tree", r.ok("write-tree"), "-p", parent, "-m", "速報: よろず商店が復旧\n\n本文\n")
	r.ok("update-ref", "refs/heads/main", second)
	return r, first, second
}

func Test_Log(t *testing.T) {
	r, first, second := newspaper(t)

	rows := strings.Split(r.ok("log", "--format=tsv"), "\n")
	require.Len(t, rows, 2)
	for i, want := range []struct{ hash, subject string }{
		{second, "速報: よろず商店が復旧"},
		{first, "よろず商店が開店"},
	} {
		columns := strings.Split(rows[i], "\t")
		require.Len(t, columns, 3)
		assert.Equal(t, want.hash, columns[0])
		assert.Regexp(t, `^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(Z|[+-]\d\d:\d\d)$`, columns[1])
		assert.Equal(t, want.subject, columns[2])
	}

	assert.Equal(t, rows[0], r.ok("log", "--format=tsv", "-n", "1"))
	assert.Equal(t, strings.Join(rows, "\n"), r.ok("log", "--format=tsv", "-n", "20"))
	assert.Equal(t, rows[1], r.ok("log", "--format=tsv", first[:7]))
	assert.Equal(t, second[:7]+" 速報: よろず商店が復旧", r.ok("log", "--oneline", "-n1"))
	assert.Empty(t, r.ok("log", "-n", "0"))
}

func Test_Log_SubjectWithTabStaysOneColumn(t *testing.T) {
	r, _, _ := newspaper(t)
	r.ok("update-ref", "HEAD", r.ok("commit-tree", r.ok("write-tree"), "-m", "a\tb"))
	assert.Len(t, strings.Split(r.ok("log", "--format=tsv", "-n", "1"), "\t"), 3)
}

func Test_History_MatchesGit(t *testing.T) {
	r, first, second := newspaper(t)

	r.git("--git-dir=.pit", "fsck", "--strict")
	assert.Equal(t, r.git("--git-dir=.pit", "log"), r.ok("log"))
	assert.Equal(t, r.git("--git-dir=.pit", "log", "--format=%H"), second+"\n"+first)
	assert.Equal(t, r.git("--git-dir=.pit", "cat-file", "-p", second), r.ok("cat-file", "-p", second))
}

func Test_RevParse_MissingRef(t *testing.T) {
	r := newRepo(t)
	for _, rev := range []string{"HEAD", "main", "refs/heads/main"} {
		res := r.run("rev-parse", rev)
		assert.NotEqual(t, 0, res.code)
		assert.Empty(t, res.stdout, "変数に説明文が入らないように、標準出力は空にする")
	}
	r.fails("log")
}

func Test_CommitTree_Errors(t *testing.T) {
	r, first, second := newspaper(t)
	tree := r.ok("write-tree")
	blob := r.ok("hash-object", "-w", "articles/1.md")
	missing := strings.Repeat("0", 39) + "1"

	tests := []struct {
		name string
		args []string
	}{
		{"treeが存在しない", []string{missing, "-m", "m"}},
		{"treeでなくblob", []string{blob, "-m", "m"}},
		{"親が存在しない", []string{tree, "-p", missing, "-m", "m"}},
		{"親がコミットでない", []string{tree, "-p", tree, "-m", "m"}},
		{"親が空", []string{tree, "-p", "", "-m", "m"}},
		{"親が2つ", []string{tree, "-p", first, "-p", second, "-m", "m"}},
		{"題名がない", []string{tree}},
		{"題名が空", []string{tree, "-m", ""}},
		{"作成者に改行", []string{tree, "-m", "m", "--author-name", "a\nb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r.fails(append([]string{"commit-tree"}, tt.args...)...)
		})
	}
}

func Test_CommitTree_Author(t *testing.T) {
	r, _, second := newspaper(t)
	assert.Contains(t, r.ok("cat-file", "-p", second), "author マチ新聞 <news@machi.test> ")

	tree := r.ok("write-tree")
	flag := r.ok("commit-tree", tree, "-m", "m", "--author-name", "住人", "--author-email", "a@machi.test")
	assert.Contains(t, r.ok("cat-file", "-p", flag), "author 住人 <a@machi.test> ")
}

func Test_UpdateRef_KeepsOldValueOnError(t *testing.T) {
	r, _, second := newspaper(t)
	tree := r.ok("write-tree")

	r.fails("update-ref", "refs/heads/main", strings.Repeat("0", 39)+"1")
	r.fails("update-ref", "refs/heads/main", tree)
	r.fails("update-ref", "../outside", second)
	assert.Equal(t, second, r.ok("rev-parse", "main"))
}

func Test_Log_StopsAtTamperedCommit(t *testing.T) {
	r, first, second := newspaper(t)

	// 最初のコミットの中身を、別の正しいコミットに差し替える
	other := r.ok("commit-tree", r.ok("write-tree"), "-m", "書き換え")
	data, err := os.ReadFile(r.objectPath(other))
	require.NoError(t, err)
	require.NoError(t, os.Remove(r.objectPath(first)))
	require.NoError(t, os.WriteFile(r.objectPath(first), data, 0o444))

	res := r.run("log", "--format=tsv")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stdout, second)
	assert.NotContains(t, res.stdout, "書き換え")
	assert.Contains(t, res.stderr, first)
}
