package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_HashObject_SameContentTwice(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "hello\n")

	first := r.ok("hash-object", "-w", "a.txt")
	assert.Equal(t, "ce013625030ba8dba906f756967f9e9ca394464a", first)

	info, err := os.Stat(r.objectPath(first))
	require.NoError(t, err)
	assert.Zero(t, info.Mode().Perm()&0o222, "オブジェクトは読み取り専用")

	assert.Equal(t, first, r.ok("hash-object", "-w", "a.txt"))
	again, err := os.Stat(r.objectPath(first))
	require.NoError(t, err)
	assert.True(t, os.SameFile(info, again), "すでにあるオブジェクトは書き直さない")
}

func Test_WriteTree_Repeatable(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "hello\n")
	r.write("photos/b.jpg", "\x00\x01")

	first := r.ok("write-tree")
	assert.Equal(t, first, r.ok("write-tree"))

	r.write("c.txt", "new\n")
	assert.NotEqual(t, first, r.ok("write-tree"))
}

func Test_WriteTree_MatchesGit(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "hello\n")
	r.write("日本語/メモ.md", "日本語の内容\n")
	r.write("run.sh", "#!/bin/sh\n")
	// ディレクトリは "a/" として並べるので、名前だけの順とは変わる
	r.write("a/x", "x\n")
	r.write("a-b", "x\n")
	r.write("a.b", "x\n")
	r.write("a0", "x\n")
	// git は空のディレクトリを記録しない
	r.in("empty/nested")
	r.in("docs/empty")
	r.write("docs/a.md", "x\n")
	require.NoError(t, os.Chmod(filepath.Join(r.dir, "run.sh"), 0o755))
	require.NoError(t, os.Symlink("a.txt", filepath.Join(r.dir, "link")))
	require.NoError(t, os.Symlink("日本語", filepath.Join(r.dir, "dirlink")))

	got := r.ok("write-tree")

	r.git("init", "-q")
	r.git("add", "--", ".", ":!.pit")
	assert.Equal(t, r.git("write-tree"), got)
}

func Test_WriteTree_OnlyEmptyDirectories(t *testing.T) {
	r := newRepo(t)
	r.in("empty/nested")
	assert.Equal(t, "4b825dc642cb6eb9a060e54bf8d69288fbee4904", r.ok("write-tree"), "リポジトリ全体が空なら、空の tree になる")
	assert.Empty(t, r.ok("cat-file", "-p", r.ok("write-tree")))
}

func Test_CatFile_Tree_MatchesGit(t *testing.T) {
	r := newRepo(t)
	for _, name := range []string{"a.txt", "日本語.md", "空白 1", `引用"符`, `back\slash`, "タブ\t", "改行\n", "bell\a\b\v\f\r\x01\x7f", "\xff\xfe", "dir/a"} {
		r.write(name, "x")
	}
	require.NoError(t, os.Symlink("a.txt", filepath.Join(r.dir, "link")))
	tree := r.ok("write-tree")
	assert.Equal(t, r.git("--git-dir=.pit", "cat-file", "-p", tree), r.ok("cat-file", "-p", tree))

	// 古い git などが作った、今は使わないモード
	entry := hashBytes(t, r.ok("hash-object", "a.txt"))
	odd := r.object("tree", "100664 a\x00"+entry+"100700 b\x00"+entry+"100640 c\x00"+entry+"100611 g\x00"+entry+"40755 d\x00"+hashBytes(t, tree)+"160000 e\x00"+entry+"120777 f\x00"+entry)
	assert.Equal(t, r.git("--git-dir=.pit", "cat-file", "-p", odd), r.ok("cat-file", "-p", odd))
}

func Test_WriteTree_ReportsUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限の検査を受けない")
	}
	r := newRepo(t)
	r.write("docs/secret.md", "secret")
	require.NoError(t, os.Chmod(filepath.Join(r.dir, "docs", "secret.md"), 0))

	assert.Contains(t, r.fails("write-tree"), "secret.md")
}

func Test_CatFile_RoundTrip(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"改行で終わる", "hello\n"},
		{"改行で終わらない", "hello"},
		{"空", ""},
		{"日本語", "日本語の内容\n"},
		{"NULを含むバイナリ", "\x00\xff\x89PNG\r\n\x00\x00blob 6\x00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			r.write("f", tt.content)
			hash := r.ok("hash-object", "-w", "f")

			for _, args := range [][]string{{"cat-file", "-p", hash}, {"cat-file", hash}} {
				res := r.run(args...)
				assert.Equal(t, 0, res.code)
				assert.Equal(t, tt.content, res.stdout)
			}
			assert.Equal(t, "blob", r.ok("cat-file", "-t", hash))
		})
	}
}
