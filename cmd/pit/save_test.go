package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 保存できていないのに成功と答えないことを確かめる。

// blockObject は、hash のオブジェクトを書けないようにする。
// 権限で止めると root では効かないので、置き場所のディレクトリをファイルに変える。
func (r *repo) blockObject(hash string) {
	r.t.Helper()
	dir := filepath.Dir(r.objectPath(hash))
	require.NoError(r.t, os.RemoveAll(dir))
	require.NoError(r.t, os.WriteFile(dir, nil, 0o644))
}

func Test_Save_ReportsWriteFailure(t *testing.T) {
	newFiles := func(t *testing.T) (r *repo, blob, sub, root string) {
		r = newRepo(t)
		r.write("sub/a.txt", "hello\n")
		blob = r.ok("hash-object", "sub/a.txt")
		root = r.ok("write-tree")
		sub = strings.Fields(r.ok("cat-file", "-p", root))[2]
		return r, blob, sub, root
	}

	t.Run("blob", func(t *testing.T) {
		r, blob, _, _ := newFiles(t)
		r.blockObject(blob)
		r.failsQuietly("hash-object", "-w", "sub/a.txt")
		r.failsQuietly("write-tree")
	})
	t.Run("サブディレクトリのtree", func(t *testing.T) {
		r, _, sub, _ := newFiles(t)
		r.blockObject(sub)
		r.failsQuietly("write-tree")
	})
	t.Run("最上位のtree", func(t *testing.T) {
		r, _, _, root := newFiles(t)
		r.blockObject(root)
		r.failsQuietly("write-tree")
	})
	t.Run("ファイルの途中", func(t *testing.T) {
		// 置き場所は作れるが、書いている途中で容量が足りなくなる場合
		r := newRepo(t)
		noise := make([]byte, 1<<20) // 圧縮しても小さくならない内容
		_, _ = rand.NewChaCha8([32]byte{}).Read(noise)
		r.write("big", string(noise))
		blob := r.ok("hash-object", "big")

		res := r.runCommand(r.shell("trap '' XFSZ; ulimit -f 100", "hash-object", "-w", "big"))
		assert.NotEqual(t, 0, res.code)
		assert.Contains(t, res.stderr, "file too large")
		assert.Empty(t, res.stdout)
		assert.NoFileExists(t, r.objectPath(blob))
	})
	t.Run("参照", func(t *testing.T) {
		r, _, _, root := newFiles(t)
		commit := r.ok("commit-tree", root, "-m", "m")
		r.write(".pit/refs/heads/main/x", commit+"\n") // main を空でないディレクトリにする
		r.failsQuietly("update-ref", "HEAD", commit)
	})
	t.Run("commit", func(t *testing.T) {
		r, _, _, root := newFiles(t)
		dirs, err := os.ReadDir(filepath.Join(r.dir, ".pit", "objects"))
		require.NoError(t, err)
		exists := map[string]bool{}
		for _, dir := range dirs {
			exists[dir.Name()] = true
		}
		for i := range 256 {
			if name := fmt.Sprintf("%02x", i); !exists[name] {
				r.blockObject(name + strings.Repeat("0", 38))
			}
		}
		// ハッシュは時刻で変わり、まれに既存のディレクトリに当たって保存できる。
		// 違うメッセージで数回試せば、必ずふさいだ場所に当たる。
		for i := range 5 {
			if r.run("commit-tree", root, "-m", fmt.Sprint(i)).code != 0 {
				return
			}
		}
		t.Fatal("保存できないのに、commit-tree が成功し続けた")
	})
}

// failsQuietly は、失敗したうえで、ハッシュを標準出力に出さないことを確かめる。
func (r *repo) failsQuietly(args ...string) {
	r.t.Helper()
	res := r.run(args...)
	assert.NotEqual(r.t, 0, res.code, "pit %v", args)
	assert.Empty(r.t, res.stdout, "pit %v", args)
	assert.NotEmpty(r.t, res.stderr, "pit %v", args)
}

func Test_Save_DoesNotReplaceUnreadableObject(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root は権限の検査を受けない")
	}
	r := newRepo(t)
	r.write("a.txt", "hello\n")
	path := r.objectPath(r.ok("hash-object", "-w", "a.txt"))
	require.NoError(t, os.Chmod(path, 0))
	before, err := os.Stat(path)
	require.NoError(t, err)

	r.failsQuietly("hash-object", "-w", "a.txt")
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after), "ほかの人だけが読めるオブジェクトかもしれない")
}

func Test_Save_RepairsBrokenObject(t *testing.T) {
	tests := []struct {
		name   string
		damage func(t *testing.T, r *repo, hash string)
	}{
		{"空", func(_ *testing.T, r *repo, hash string) { r.replaceObject(hash, nil) }},
		{"途中で切れた", func(t *testing.T, r *repo, hash string) {
			data, err := os.ReadFile(r.objectPath(hash))
			require.NoError(t, err)
			r.replaceObject(hash, data[:len(data)/2])
		}},
		{"別の内容", func(t *testing.T, r *repo, hash string) {
			r.write("other", "other\n")
			data, err := os.ReadFile(r.objectPath(r.ok("hash-object", "-w", "other")))
			require.NoError(t, err)
			r.replaceObject(hash, data)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRepo(t)
			r.write("a.txt", "hello\n")
			hash := r.ok("hash-object", "-w", "a.txt")
			tt.damage(t, r, hash)

			assert.Equal(t, hash, r.ok("hash-object", "-w", "a.txt"))
			assert.Equal(t, "hello", r.ok("cat-file", "-p", hash))
			assert.Empty(t, r.ok("fsck"))
		})
	}
}

func Test_Save_FollowsUmask(t *testing.T) {
	r := newRepo(t)
	umask := func(mask string, args ...string) string {
		t.Helper()
		res := r.runCommand(r.shell("umask "+mask, args...))
		require.Equal(t, 0, res.code, res.stderr)
		return strings.TrimSuffix(res.stdout, "\n")
	}
	mode := func(path string) string {
		info, err := os.Stat(path)
		require.NoError(t, err)
		return fmt.Sprintf("%o", info.Mode().Perm())
	}

	// どの値も git と同じ
	for _, tt := range []struct{ umask, object, dir, ref string }{
		{"022", "444", "755", "644"},
		{"077", "400", "700", "600"},
		{"002", "444", "775", "664"},
	} {
		blobDir := func(blob string) string { return filepath.Dir(r.objectPath(blob)) }
		r.write("a.txt", "umask "+tt.umask+"\n")
		blob := umask(tt.umask, "hash-object", "-w", "a.txt")
		assert.Equal(t, tt.object, mode(r.objectPath(blob)), "umask %s", tt.umask)
		assert.Equal(t, tt.dir, mode(blobDir(blob)), "umask %s", tt.umask)

		commit := umask(tt.umask, "commit-tree", umask(tt.umask, "write-tree"), "-m", "m")
		umask(tt.umask, "update-ref", "HEAD", commit)
		assert.Equal(t, tt.ref, mode(filepath.Join(r.dir, ".pit/refs/heads/main")), "umask %s", tt.umask)
	}
}

func Test_ReportsOutputFailure(t *testing.T) {
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("/dev/full がない")
	}
	r := newRepo(t)
	r.write("a.txt", "hello\n")
	tree := r.ok("write-tree")
	commit := r.ok("commit-tree", tree, "-m", "m")
	r.ok("update-ref", "HEAD", commit)

	for _, args := range [][]string{
		{"hash-object", "a.txt"},
		{"write-tree"},
		{"commit-tree", tree, "-m", "m"},
		{"rev-parse", "HEAD"},
		{"cat-file", "-t", tree},
		{"cat-file", "-p", tree},
		{"log"},
		{"init", "new"},
	} {
		full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		require.NoError(t, err)
		cmd := r.command(args...)
		cmd.Stdout = full
		res := r.runCommand(cmd)
		require.NoError(t, full.Close())
		assert.NotEqual(t, 0, res.code, "pit %v", args)
		assert.NotEmpty(t, res.stderr, "pit %v", args)
	}
}

func Test_Git_IgnoresCallersRepository(t *testing.T) {
	outer := newRepo(t)
	outer.git("init", "-q")
	t.Setenv("GIT_DIR", filepath.Join(outer.dir, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(outer.dir, ".git", "index"))

	r := newRepo(t)
	r.write("a.txt", "hello\n")
	r.git("init", "-q")
	r.git("add", "a.txt")

	assert.FileExists(t, filepath.Join(r.dir, ".git", "index"))
	assert.NoFileExists(t, filepath.Join(outer.dir, ".git", "index"))
}
