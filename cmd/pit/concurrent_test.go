//go:build unix

package main

import (
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fsck が一覧を読んだあとに、ほかのコマンドが保存しても、「ない」と報告しない。
func Test_Fsck_WhileSaving(t *testing.T) {
	out, _, _ := fsckWhileSaving(t, true)
	assert.Empty(t, out)

	out, docs, blob := fsckWhileSaving(t, false)
	assert.Equal(t, docs+"\tentry \"1.md\": blob "+blob+" is missing\n", out, "増えたものの先も調べる")
}

// fsckWhileSaving は、fsck が一覧を読んでから中身を読むまでの間に、コミットを1つ増やす。
// complete でなければ、そのコミットの blob が1つ欠けている。
func fsckWhileSaving(t *testing.T, complete bool) (out, docs, blob string) {
	t.Helper()
	r, first, second := twoCommitRepo(t)
	r.write("docs/1.md", "あとから保存する内容\n")
	later := r.ok("commit-tree", r.ok("write-tree"), "-p", second, "-m", "あとから保存する")
	blob = r.ok("hash-object", "docs/1.md")
	docs = r.git("--git-dir=.pit", "rev-parse", later+":docs")

	// 一覧を読むときには、これらがまだない
	hide := func(h string) (restore func()) {
		data, err := os.ReadFile(r.objectPath(h))
		require.NoError(t, err)
		require.NoError(t, os.Remove(r.objectPath(h)))
		return func() { require.NoError(t, os.WriteFile(r.objectPath(h), data, 0o444)) }
	}
	restoreBlob, restoreDocs, restoreLater := hide(blob), hide(docs), hide(later)

	// fsck は一覧を読み終えてから中身を読むので、first を名前付きパイプにすると、
	// こちらが内容を書き込むまで、その間で止まる
	data, err := os.ReadFile(r.objectPath(first))
	require.NoError(t, err)
	require.NoError(t, os.Remove(r.objectPath(first)))
	require.NoError(t, syscall.Mkfifo(r.objectPath(first), 0o644))
	done := make(chan result, 1)
	go func() { done <- r.run("fsck") }()
	pipe, err := os.OpenFile(r.objectPath(first), os.O_WRONLY, 0)
	require.NoError(t, err)
	if complete {
		restoreBlob()
	}
	restoreDocs()
	restoreLater()
	r.write(".pit/refs/heads/main", later+"\n")
	_, err = pipe.Write(data)
	require.NoError(t, err)
	require.NoError(t, pipe.Close())

	res := <-done
	return res.stdout, docs, blob
}
