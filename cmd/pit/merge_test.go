package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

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
	r, _, commits := mergeRepo(t)
	assert.Equal(t, r.git("--git-dir=.pit", "log"), r.ok("log"))
	for _, args := range [][]string{{"-n", "1"}, {"-n", "3"}, {commits["right2"]}} {
		git := append([]string{"--git-dir=.pit", "log", "--oneline", "--abbrev=7"}, args...)
		assert.Equal(t, r.git(git...), r.ok(append([]string{"log", "--oneline"}, args...)...), "%v", args)
	}
	assert.Equal(t, 1, strings.Count(r.ok("log", "--oneline"), " base"), "合流しても、同じコミットは1回だけ出す")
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
	r.git("--git-dir=.pit", "tag", "tree", tree)
	assert.Empty(t, r.ok("fsck"), "git で作ったマージとタグも正常")

	require.NoError(t, os.Remove(r.objectPath(commits["right1"])))
	assert.Equal(t, commits["right2"]+"\tparent: commit "+commits["right1"]+" is missing", strings.TrimSpace(r.run("fsck").stdout))

	require.NoError(t, os.Remove(r.objectPath(commits["merge"])))
	assert.Contains(t, r.run("fsck").stdout, "object: commit "+commits["merge"]+" is missing", "タグの指す先も調べる")
}

func Test_Fsck_PackIsUnsupported(t *testing.T) {
	r, _, _ := mergeRepo(t)
	r.git("--git-dir=.pit", "repack", "-q", "-a")
	res := r.run("fsck")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.stderr, "packfiles are not supported", "壊れているのではなく、調べられないと伝える")
	assert.Empty(t, res.stdout)
}

func Test_CatFile_AcceptsRevisions(t *testing.T) {
	r, _, commits := mergeRepo(t)
	want := r.ok("cat-file", "-p", commits["merge"])
	for _, rev := range []string{"HEAD", "main", "refs/heads/main", commits["merge"][:7]} {
		assert.Equal(t, want, r.ok("cat-file", "-p", rev), rev)
		assert.Equal(t, "commit", r.ok("cat-file", "-t", rev), rev)
	}
	r.fails("cat-file", "-p", "nothing")
}
