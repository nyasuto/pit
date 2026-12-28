package main

import (
	"os"
	"os/exec"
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
	r := outsideRepository(t)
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
	r.write(".pit/config", "[user]\n\tname = A\n")
	require.NoError(t, os.Symlink("refs/heads/none", filepath.Join(r.dir, ".pit", "HEAD"))) // 行き先のないリンク

	// 黙って外側のリポジトリを使うと、どこに保存したか分からなくなる
	assert.Contains(t, r.fails("hash-object", "-w", "a.txt"), "pit init")

	r.ok("init")
	blob := r.ok("hash-object", "-w", "a.txt")
	assert.Equal(t, "hello", r.ok("cat-file", "-p", blob))
	assert.Empty(t, r.ok("fsck"))
	config, err := os.ReadFile(filepath.Join(r.dir, ".pit", "config"))
	require.NoError(t, err)
	assert.Contains(t, string(config), "name = A", "書いてあった設定は残す")
	assert.Contains(t, r.fails("init"), "already exists")
}

// HEAD があれば初期化済みと見なすので、途中で失敗した init が HEAD を残してはいけない。
func Test_Init_FailureCanBeRetried(t *testing.T) {
	if _, err := exec.LookPath("prlimit"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("CI では init の失敗のテストを飛ばさない")
		}
		t.Skip("prlimit がない")
	}
	r := &repo{t: t, dir: t.TempDir()}
	// HEAD は書けるが、それより大きい config は書けない制限をかける
	res := r.runCommand(r.shell("trap '' XFSZ; prlimit --pid $$ --fsize=50", "init"))
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "file too large")
	assert.NoFileExists(t, filepath.Join(r.dir, ".pit", "HEAD"))

	r.ok("init")
	assert.Empty(t, r.ok("fsck"))
}

func Test_Find_FollowsSymlinkedDirectory(t *testing.T) {
	inner := newRepo(t)
	inner.write("sub/a.txt", "hello\n")
	outer := newRepo(t)
	require.NoError(t, os.Symlink(filepath.Join(inner.dir, "sub"), filepath.Join(outer.dir, "link")))

	blob := outer.in("link").ok("hash-object", "-w", "a.txt")
	assert.FileExists(t, inner.objectPath(blob), "git と同じく、リンク先のリポジトリに保存する")
	assert.NoFileExists(t, outer.objectPath(blob))
}

func Test_OtherUsersRepository(t *testing.T) {
	r := newRepo(t)
	r.write("a.txt", "secret\n")
	if os.Geteuid() == 0 {
		require.NoError(t, os.Chown(filepath.Join(r.dir, ".pit"), 65534, 65534))
	} else {
		// 一般ユーザーは持ち主を変えられないので、root のディレクトリを指させる
		require.NoError(t, os.RemoveAll(filepath.Join(r.dir, ".pit")))
		require.NoError(t, os.Symlink("/", filepath.Join(r.dir, ".pit")))
	}

	assert.Contains(t, r.fails("hash-object", "-w", "a.txt"), "another user")
	assert.Contains(t, r.in("sub").fails("write-tree"), "another user")
	assert.Contains(t, r.fails("init"), "another user")
}

// 持ち主を変えられる root でだけ試せる場合。
func Test_OtherUsersRepository_AsRoot(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("持ち主を変えられるのは root だけ")
	}
	giveAway := func(t *testing.T, path string) {
		require.NoError(t, os.Lchown(path, 65534, 65534))
	}

	t.Run("最上位が他人のもの", func(t *testing.T) {
		r := newRepo(t)
		giveAway(t, r.dir)
		assert.Contains(t, r.fails("write-tree"), "another user")
	})
	t.Run("リンクだけが他人のもの", func(t *testing.T) {
		r := newRepo(t)
		require.NoError(t, os.Rename(filepath.Join(r.dir, ".pit"), filepath.Join(r.dir, "mine")))
		require.NoError(t, os.Symlink("mine", filepath.Join(r.dir, ".pit")))
		r.ok("write-tree")
		giveAway(t, filepath.Join(r.dir, ".pit"))
		assert.Contains(t, r.fails("write-tree"), "another user")
	})
	t.Run("initは何も残さず断る", func(t *testing.T) {
		r := &repo{t: t, dir: t.TempDir()}
		giveAway(t, r.dir)
		assert.Contains(t, r.fails("init"), "another user")
		assert.NoDirExists(t, filepath.Join(r.dir, ".pit"))
	})
	t.Run("許可した場所", func(t *testing.T) {
		r := &repo{t: t, dir: t.TempDir()}
		giveAway(t, r.dir)
		root, err := filepath.EvalSymlinks(r.dir)
		require.NoError(t, err)

		r.env = []string{"PIT_SAFE_DIRECTORY=/elsewhere"}
		r.fails("init")
		r.env = []string{"PIT_SAFE_DIRECTORY=" + root}
		r.ok("init")
		r.env = []string{"PIT_SAFE_DIRECTORY=*"}
		r.ok("write-tree")
	})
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

func Test_CommitTree_MultipleMessages_MatchesGit(t *testing.T) {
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
