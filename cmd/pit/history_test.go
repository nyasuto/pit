package main

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// twoCommitRepo は、ファイルを1つずつ書き足して2回コミットしたリポジトリを作る。
func twoCommitRepo(t *testing.T) (r *repo, first, second string) {
	t.Helper()
	r = newRepo(t)
	r.env = []string{"PIT_AUTHOR_NAME=山田 太郎", "PIT_AUTHOR_EMAIL=taro@example.com", "TZ=Asia/Tokyo"}

	r.write("docs/1.md", "最初の内容\n")
	first = r.ok("commit-tree", r.ok("write-tree"), "-m", "最初のコミット")
	r.ok("update-ref", "refs/heads/main", first)

	r.write("docs/2.md", "追加した内容\n")
	parent := r.ok("rev-parse", "refs/heads/main")
	second = r.ok("commit-tree", r.ok("write-tree"), "-p", parent, "-m", "2つ目のコミット\n\n本文\n")
	r.ok("update-ref", "refs/heads/main", second)
	return r, first, second
}

func Test_Log(t *testing.T) {
	r, first, second := twoCommitRepo(t)

	rows := strings.Split(r.ok("log", "--format=tsv"), "\n")
	require.Len(t, rows, 2)
	for i, want := range []struct{ hash, subject string }{
		{second, "2つ目のコミット"},
		{first, "最初のコミット"},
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
	assert.Equal(t, second[:7]+" 2つ目のコミット", r.ok("log", "--oneline", "-n1"))
	assert.Empty(t, r.ok("log", "-n", "0"))
}

func Test_Log_SubjectWithTabStaysOneColumn(t *testing.T) {
	r, _, _ := twoCommitRepo(t)
	r.ok("update-ref", "HEAD", r.ok("commit-tree", r.ok("write-tree"), "-m", "a\tb"))
	assert.Len(t, strings.Split(r.ok("log", "--format=tsv", "-n", "1"), "\t"), 3)
}

func Test_History_MatchesGit(t *testing.T) {
	r, first, second := twoCommitRepo(t)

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
	r, first, _ := twoCommitRepo(t)
	tree := r.ok("write-tree")
	blob := r.ok("hash-object", "-w", "docs/1.md")
	missing := strings.Repeat("0", 39) + "1"

	tests := []struct {
		name string
		args []string
	}{
		{"treeが存在しない", []string{missing, "-m", "m"}},
		{"treeでなくblob", []string{blob, "-m", "m"}},
		{"親が存在しない", []string{tree, "-p", missing, "-m", "m"}},
		{"親がコミットでない", []string{tree, "-p", tree, "-m", "m"}},
		{"2つ目の親が存在しない", []string{tree, "-p", first, "-p", missing, "-m", "m"}},
		{"2つ目の親がコミットでない", []string{tree, "-p", first, "-p", tree, "-m", "m"}},
		{"親が空", []string{tree, "-p", "", "-m", "m"}},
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
	r, _, second := twoCommitRepo(t)
	assert.Contains(t, r.ok("cat-file", "-p", second), "author 山田 太郎 <taro@example.com> ")

	tree := r.ok("write-tree")
	flag := r.ok("commit-tree", tree, "-m", "m", "--author-name", "鈴木 花子", "--author-email", "hanako@example.com")
	assert.Contains(t, r.ok("cat-file", "-p", flag), "author 鈴木 花子 <hanako@example.com> ")
}

func Test_UpdateRef_KeepsOldValueOnError(t *testing.T) {
	r, _, second := twoCommitRepo(t)
	tree := r.ok("write-tree")

	r.fails("update-ref", "refs/heads/main", strings.Repeat("0", 39)+"1")
	r.fails("update-ref", "refs/heads/main", tree)
	r.fails("update-ref", "../outside", second)
	assert.Equal(t, second, r.ok("rev-parse", "main"))
}

func Test_Log_StopsAtTamperedCommit(t *testing.T) {
	r, first, second := twoCommitRepo(t)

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
