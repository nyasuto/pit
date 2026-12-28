package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mergeRepo は、枝分かれして合流する履歴を git で作る。
//
//	base ─ left1 ─ left2 ─ merge（main）
//	   └── right1 ─ right2 ─┘
func mergeRepo(t *testing.T) (r *repo, tree string, commits map[string]string) {
	t.Helper()
	r = newRepo(t)
	r.write("a.txt", "hello\n")
	tree = r.ok("write-tree")
	commits = map[string]string{}
	for _, c := range []struct {
		name    string
		date    int
		parents []string
	}{
		{"base", 100, nil},
		{"left1", 200, []string{"base"}},
		{"right1", 300, []string{"base"}},
		{"right2", 400, []string{"right1"}},
		{"left2", 400, []string{"left1"}}, // right2 と同じ日時
		{"merge", 500, []string{"left2", "right2"}},
	} {
		args := []string{"--git-dir=.pit", "commit-tree", tree, "-m", c.name}
		for _, parent := range c.parents {
			args = append(args, "-p", commits[parent])
		}
		r.env = []string{
			"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@example.com", "GIT_AUTHOR_DATE=@1 +0900",
			"GIT_COMMITTER_NAME=B", "GIT_COMMITTER_EMAIL=b@example.com", fmt.Sprintf("GIT_COMMITTER_DATE=@%d +0000", c.date),
		}
		commits[c.name] = r.git(args...)
	}
	r.ok("update-ref", "refs/heads/main", commits["merge"])
	return r, tree, commits
}

func Test_Merge_Log_MatchesGit(t *testing.T) {
	r, tree, commits := mergeRepo(t)
	octopus := r.ok("commit-tree", tree, "-m", "octopus", "-p", commits["merge"], "-p", commits["left1"], "-p", commits["right1"])
	assert.Equal(t, r.git("--git-dir=.pit", "log", octopus), r.ok("log", octopus))
	for _, args := range [][]string{{"-n", "1"}, {"-n", "3"}, {commits["right2"]}} {
		git := append([]string{"--git-dir=.pit", "log", "--oneline", "--abbrev=7"}, args...)
		assert.Equal(t, r.git(git...), r.ok(append([]string{"log", "--oneline"}, args...)...), "%v", args)
	}
	assert.Equal(t, 1, strings.Count(r.ok("log", "--oneline"), " base"), "合流しても、同じコミットは1回だけ出す")
	assert.Contains(t, r.ok("log", "--format=tsv", "-n", "1"), "\t"+r.git("--git-dir=.pit", "log", "-1", "--format=%aI")+"\t",
		"committer ではなく author の日時を出す")
}

func Test_Log_ManyParents(t *testing.T) {
	r, tree, commits := mergeRepo(t)
	// 圧縮すると小さいので、受け取ったリポジトリに紛れていても気づけない
	content := "tree " + tree + "\n" + strings.Repeat("parent "+commits["base"]+"\n", 200_000) +
		"author A <a@example.com> 1 +0000\ncommitter A <a@example.com> 1 +0000\n\nm\n"
	r.write("commit", content)
	h := r.git("--git-dir=.pit", "hash-object", "-t", "commit", "-w", "--literally", "commit")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pit := r.command("log", "-n", "1", h)
	cmd := exec.CommandContext(ctx, pit.Path, pit.Args[1:]...)
	cmd.Dir, cmd.Env = pit.Dir, pit.Env
	assert.Equal(t, 0, r.runCommand(cmd).code, "親の数に比例する時間で終わる")
}

func Test_Log_CommitWithoutMessage(t *testing.T) {
	r, tree, commits := mergeRepo(t)
	r.write("commit", "tree "+tree+"\nparent "+commits["base"]+"\nauthor A <a@example.com> 1 +0000\ncommitter A <a@example.com> 600 +0000\n")
	h := r.git("--git-dir=.pit", "hash-object", "-t", "commit", "-w", "commit")
	assert.Equal(t, r.git("--git-dir=.pit", "log", h), r.ok("log", h))
	assert.Empty(t, r.ok("fsck"))
}

func Test_Merge_CommitTree_MatchesGit(t *testing.T) {
	r, tree, commits := mergeRepo(t)
	r.env = []string{"PIT_AUTHOR_NAME=A", "PIT_AUTHOR_EMAIL=a@example.com"}
	merge := r.ok("commit-tree", tree, "-p", commits["left2"], "-p", commits["right2"], "-p", commits["left2"], "-m", "m")
	assert.Equal(t, commits["left2"]+" "+commits["right2"], r.git("--git-dir=.pit", "log", "-1", "--format=%P", merge),
		"順番を保ち、重なった親は git と同じく除く")
	r.git("--git-dir=.pit", "fsck", "--strict")
}

func Test_Fsck_MergeAndTags(t *testing.T) {
	r, tree, commits := mergeRepo(t)
	r.git("--git-dir=.pit", "tag", "-a", "v1", "-m", "タグ", commits["merge"])
	r.git("--git-dir=.pit", "tag", "-a", "tag-of-tag", "-m", "タグ", "v1")
	r.git("--git-dir=.pit", "tag", "-a", "tag-of-tree", "-m", "タグ", tree)
	r.git("--git-dir=.pit", "tag", "tree", tree)
	r.git("--git-dir=.pit", "update-ref", "refs/keep/v1", "refs/tags/v1")
	r.git("--git-dir=.pit", "fsck", "--strict")
	assert.Empty(t, r.ok("fsck"), "git で作ったマージとタグも正常")

	r.write(".pit/refs/heads/tree", tree+"\n")
	assert.Equal(t, "refs/heads/tree\t"+tree+" is a tree, not a commit", strings.TrimSpace(r.run("fsck").stdout))
	require.NoError(t, os.Remove(filepath.Join(r.dir, ".pit/refs/heads/tree")))

	r.write(".pit/HEAD", "ref: refs/keep/v1\n")
	assert.Equal(t, "HEAD\tpoints to refs/keep/v1, not a branch", strings.TrimSpace(r.run("fsck").stdout))
	r.write(".pit/HEAD", "ref: refs/heads/main\n")

	r.write(".pit/refs/tags/lost", strings.Repeat("1", 40)+"\n")
	assert.Equal(t, "refs/tags/lost\tobject "+strings.Repeat("1", 40)+" is missing", strings.TrimSpace(r.run("fsck").stdout))
	require.NoError(t, os.Remove(filepath.Join(r.dir, ".pit/refs/tags/lost")))

	r.write("tag", "object "+commits["merge"]+"\ntype commit\n")
	cut := r.git("--git-dir=.pit", "hash-object", "-t", "tag", "-w", "--literally", "tag")
	assert.Equal(t, cut+"\tinvalid tag: no tag name", strings.TrimSpace(r.run("fsck").stdout))
	require.NoError(t, os.Remove(r.objectPath(cut)))

	// right2 は、マージの2つ目の親
	require.NoError(t, os.Remove(r.objectPath(commits["right2"])))
	assert.Equal(t, commits["merge"]+"\tparent: commit "+commits["right2"]+" is missing", strings.TrimSpace(r.run("fsck").stdout))

	require.NoError(t, os.Remove(r.objectPath(commits["merge"])))
	assert.Contains(t, r.run("fsck").stdout, "object: commit "+commits["merge"]+" is missing", "タグの指す先も調べる")
}

func Test_Fsck_Pack(t *testing.T) {
	r, _, commits := mergeRepo(t)
	require.NoError(t, os.MkdirAll(filepath.Join(r.dir, ".pit/objects/info"), 0o755))
	r.write(".pit/objects/pack/tmp_pack_abc", "中断した git の残り")
	assert.Empty(t, r.ok("fsck"), "packfile そのものがなければ、すべて調べられる")

	r.git("--git-dir=.pit", "repack", "-q", "-a", "-d")
	r.write("new.txt", "まだ packfile に入っていない\n")
	loose := r.ok("hash-object", "-w", "new.txt")
	res := r.run("fsck")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "packfiles are not supported", "壊れているのではなく、調べられないと伝える")
	assert.Empty(t, res.stdout)
	assert.Contains(t, r.fails("log", commits["merge"]), "packfiles are not supported", "見つからない理由を伝える")

	r.replaceObject(loose, nil)
	res = r.run("fsck")
	assert.Contains(t, res.stdout, loose+"\t", "packfile の外は調べる")
	assert.Contains(t, res.stderr, "packfiles are not supported")
}

func Test_CatFile_AcceptsRevisions(t *testing.T) {
	r, _, commits := mergeRepo(t)
	want := r.ok("cat-file", "-p", commits["merge"])
	for _, rev := range []string{"HEAD", "main", "refs/heads/main", commits["merge"][:7]} {
		assert.Equal(t, want, r.ok("cat-file", "-p", rev), rev)
		assert.Equal(t, "commit", r.ok("cat-file", "-t", rev), rev)
	}
	r.fails("cat-file", "-p", "nothing")
	r.fails("cat-file", "-p", strings.Repeat("1", 40))
	r.fails("log", strings.Repeat("1", 40))
}

func Test_CatFile_ShowsTamperedContent(t *testing.T) {
	r := newRepo(t)
	r.write("a", "本物")
	r.write("b", "差し替え")
	h := r.ok("hash-object", "-w", "a")
	fake, err := os.ReadFile(r.objectPath(r.ok("hash-object", "-w", "b")))
	require.NoError(t, err)
	r.replaceObject(h, fake)
	assert.Equal(t, r.git("--git-dir=.pit", "cat-file", "-p", h), r.ok("cat-file", "-p", h), "壊れた内容も調べられる")
	r.fails("fsck")
}
