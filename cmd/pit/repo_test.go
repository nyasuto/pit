package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Subdirectory_UsesTheSameRepository(t *testing.T) {
	r := newRepo(t)
	r.write("top.txt", "top\n")
	r.write("a/b/deep.txt", "deep\n")
	root := r.ok("write-tree")
	sub := r.in("a/b")

	assert.Equal(t, root, sub.ok("write-tree"), "どこで実行しても、リポジトリ全体のtreeになる")

	// ファイル名は、実行した場所から見たパスのまま
	sub.write("new.txt", "new\n")
	blob := sub.ok("hash-object", "-w", "new.txt")
	assert.Equal(t, "new", r.ok("cat-file", "-p", blob))

	commit := sub.ok("commit-tree", root, "-m", "m")
	sub.ok("update-ref", "HEAD", commit)
	assert.Equal(t, commit, r.ok("rev-parse", "main"))
	assert.Equal(t, r.ok("log"), sub.ok("log"))
	assert.Empty(t, sub.ok("fsck"))
	assert.NoDirExists(t, filepath.Join(sub.dir, ".pit"))
}

func Test_OutsideRepository(t *testing.T) {
	r := &repo{t: t, dir: t.TempDir()}
	r.write("a.txt", "hello\n")
	zero := "0000000000000000000000000000000000000000"
	for _, args := range [][]string{
		{"hash-object", "-w", "a.txt"},
		{"write-tree"},
		{"cat-file", "-p", zero},
		{"commit-tree", zero, "-m", "m"},
		{"update-ref", "HEAD", zero},
		{"rev-parse", "HEAD"},
		{"log"},
		{"fsck"},
	} {
		assert.Contains(t, r.fails(args...), "not a pit repository", "pit %v", args)
	}
	assert.NoDirExists(t, filepath.Join(r.dir, ".pit"), "保存先を勝手に作らない")

	// 保存しないなら、git と同じくリポジトリがなくても計算できる
	assert.Equal(t, "ce013625030ba8dba906f756967f9e9ca394464a", r.ok("hash-object", "a.txt"))
}

// 以前の版は、リポジトリの外で保存すると objects だけの .pit を作っていた。
func Test_IncompleteRepository(t *testing.T) {
	outer := newRepo(t)
	outer.write("sub/a.txt", "hello\n")
	r := outer.in("sub")
	require.NoError(t, os.MkdirAll(filepath.Join(r.dir, ".pit", "objects"), 0o755))

	// 黙って外側のリポジトリを使うと、どこに保存したか分からなくなる
	assert.Contains(t, r.fails("hash-object", "-w", "a.txt"), "pit init")

	r.ok("init")
	blob := r.ok("hash-object", "-w", "a.txt")
	assert.Equal(t, "hello", r.ok("cat-file", "-p", blob))
	assert.Empty(t, r.ok("fsck"))
	assert.Contains(t, r.fails("init"), "already exists")
}

func Test_UpdateRef_BrokenHeadIsNotOverwritten(t *testing.T) {
	for _, head := range []string{"", "junk\n", "refs/heads/main\n", "ref: \n"} {
		r := newRepo(t)
		r.write("a.txt", "hello\n")
		commit := r.ok("commit-tree", r.ok("write-tree"), "-m", "m")
		r.write(".pit/HEAD", head)

		r.fails("update-ref", "HEAD", commit)
		got, err := os.ReadFile(filepath.Join(r.dir, ".pit", "HEAD"))
		require.NoError(t, err)
		assert.Equal(t, head, string(got))
		assert.Contains(t, r.run("fsck").stdout, "HEAD\t", "HEAD %q", head)
	}
}

func Test_UpdateRef_HeadWithoutSpace(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "hello\n")
	r.write(".pit/HEAD", "ref:refs/heads/topic\n")
	commit := r.ok("commit-tree", r.ok("write-tree"), "-m", "m")
	r.ok("update-ref", "HEAD", commit)
	assert.Equal(t, commit, r.ok("rev-parse", "topic"), "git と同じく ref: の後の空白はなくてもよい")
}

func Test_CommitTree_MultipleMessages(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"題名と本文", []string{"-m", "題名", "-m", "本文"}},
		{"改行で終わる", []string{"-m", "題名\n", "-m", "本文\n"}},
		{"空の段落", []string{"-m", "題名", "-m", "", "-m", "本文"}},
		{"カンマを含む", []string{"-m", "a,b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			r.write("a.txt", "hello\n")
			tree := r.ok("write-tree")
			message := func(commit string) string {
				return r.git("--git-dir=.pit", "log", "-1", "--format=%B", commit)
			}
			want := message(r.git(append([]string{"--git-dir=.pit", "-c", "user.name=A", "-c", "user.email=a@example.com", "commit-tree", tree}, tt.args...)...))
			assert.Equal(t, want, message(r.ok(append([]string{"commit-tree", tree}, tt.args...)...)))
		})
	}
}
