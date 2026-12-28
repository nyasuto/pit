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
	assert.Equal(t, os.FileMode(0o444), info.Mode().Perm())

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
	r.write("記事/速報.md", "よろず商店が復旧\n")
	r.write("run.sh", "#!/bin/sh\n")
	require.NoError(t, os.Chmod(filepath.Join(r.dir, "run.sh"), 0o755))
	require.NoError(t, os.Symlink("a.txt", filepath.Join(r.dir, "link")))
	require.NoError(t, os.Symlink("記事", filepath.Join(r.dir, "dirlink")))

	got := r.ok("write-tree")

	r.git("init", "-q")
	r.git("add", "--", "a.txt", "記事", "run.sh", "link", "dirlink")
	assert.Equal(t, r.git("write-tree"), got)
}

func Test_WriteTree_ReportsUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限の検査を受けない")
	}
	r := newRepo(t)
	r.write("articles/secret.md", "secret")
	require.NoError(t, os.Chmod(filepath.Join(r.dir, "articles", "secret.md"), 0))

	assert.Contains(t, r.fails("write-tree"), "secret.md")
}

func Test_WriteTree_ReportsBrokenStore(t *testing.T) {
	r := newRepo(t)
	r.write("sub/a.txt", "hello\n")
	// objects/ce をファイルにして、サブディレクトリの blob を保存できなくする
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, ".pit", "objects", "ce"), nil, 0o644))

	assert.Contains(t, r.fails("write-tree"), "a.txt")
}
