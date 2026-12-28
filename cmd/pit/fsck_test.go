package main

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Fsck_Healthy(t *testing.T) {
	r := newRepo(t)
	assert.Empty(t, r.ok("fsck"), "空のリポジトリも正常")

	r, _, _ = twoCommitRepo(t)
	r.ok("update-ref", "refs/tags/v1", "main")
	// 書き込み中に落ちた残りは、問題として数えない
	r.write(".pit/refs/heads/.tmp-1", "")
	r.write(".pit/objects/ce/.tmp-1", "half")
	assert.Empty(t, r.ok("fsck"))
}

func Test_Fsck_Problems(t *testing.T) {
	const content = "最初の内容\n"

	tests := []struct {
		name   string
		damage func(r *repo, blob, commit string)
		want   func(blob, commit string) []string // 出力に含まれるはずの文字列
	}{
		{
			name: "blobを別の内容に差し替えた",
			damage: func(r *repo, blob, _ string) {
				r.write("fake.md", "改ざん\n")
				fake, err := os.ReadFile(r.objectPath(r.ok("hash-object", "-w", "fake.md")))
				require.NoError(r.t, err)
				r.replaceObject(blob, fake)
			},
			want: func(blob, _ string) []string {
				return []string{blob + "\t", "content hashes to", `entry "1.md": blob ` + blob + " is broken"}
			},
		},
		{
			name:   "blobのファイルが空になった",
			damage: func(r *repo, blob, _ string) { r.replaceObject(blob, nil) },
			want:   func(blob, _ string) []string { return []string{blob + "\t"} },
		},
		{
			name:   "blobが消えた",
			damage: func(r *repo, blob, _ string) { require.NoError(r.t, os.Remove(r.objectPath(blob))) },
			want:   func(blob, _ string) []string { return []string{"blob " + blob + " is missing"} },
		},
		{
			name:   "コミットが消えた",
			damage: func(r *repo, _, commit string) { require.NoError(r.t, os.Remove(r.objectPath(commit))) },
			want: func(_, commit string) []string {
				return []string{"parent: commit " + commit + " is missing"}
			},
		},
		{
			name:   "参照が空になった",
			damage: func(r *repo, _, _ string) { r.write(".pit/refs/heads/main", "") },
			want:   func(_, _ string) []string { return []string{"refs/heads/main\t"} },
		},
		{
			name:   "参照がコミットでないものを指す",
			damage: func(r *repo, blob, _ string) { r.write(".pit/refs/heads/main", blob+"\n") },
			want:   func(_, _ string) []string { return []string{"refs/heads/main\t", "not a commit"} },
		},
		{
			name:   "HEADが空になった",
			damage: func(r *repo, _, _ string) { r.write(".pit/HEAD", "") },
			want:   func(_, _ string) []string { return []string{"HEAD\t"} },
		},
		{
			name: "HEADが直接指すコミットが消えた",
			damage: func(r *repo, _, commit string) {
				r.write(".pit/HEAD", commit+"\n")
				require.NoError(r.t, os.Remove(r.objectPath(commit)))
			},
			want: func(_, commit string) []string { return []string{"HEAD\tcommit " + commit + " is missing"} },
		},
		{
			name:   "ブランチの先頭のコミットが消えた",
			damage: func(r *repo, _, _ string) { require.NoError(r.t, os.Remove(r.objectPath(r.ok("rev-parse", "main")))) },
			want:   func(_, _ string) []string { return []string{"refs/heads/main\tcommit ", " is missing"} },
		},
		{
			name: "コミットの指すtreeが消えた",
			damage: func(r *repo, _, commit string) {
				tree := strings.Fields(r.ok("cat-file", "-p", commit))[1]
				require.NoError(r.t, os.Remove(r.objectPath(tree)))
			},
			want: func(_, commit string) []string { return []string{commit + "\ttree: tree ", " is missing"} },
		},
		{
			name: "コミットの指すtreeと親が別の種類",
			damage: func(r *repo, blob, _ string) {
				r.object("commit", "tree "+blob+"\nparent "+blob+"\nauthor A <a@x> 1 +0000\ncommitter A <a@x> 1 +0000\n\nm\n")
			},
			want: func(blob, _ string) []string {
				return []string{"\ttree: " + blob + " is a blob, not a tree", "\tparent: " + blob + " is a blob, not a commit"}
			},
		},
		{
			name:   "コミットの形が壊れている",
			damage: func(r *repo, _, _ string) { r.object("commit", "tree x\n\nm\n") },
			want:   func(_, _ string) []string { return []string{"\tinvalid commit: "} },
		},
		{
			name: "treeの項目が別の種類",
			damage: func(r *repo, _, commit string) {
				r.object("tree", "100644 a\x00"+hashBytes(r.t, commit))
			},
			want: func(_, commit string) []string {
				return []string{"\tentry \"a\": " + commit + " is a commit, not a blob"}
			},
		},
		{
			name: "treeの形が壊れている",
			damage: func(r *repo, _, _ string) {
				r.object("tree", "100644 a")
			},
			want: func(_, _ string) []string { return []string{"\tinvalid tree: "} },
		},
		{
			name: "時差が数字4桁でないコミットの先が消えた",
			damage: func(r *repo, _, commit string) {
				lost := strings.Repeat("1", 40)
				odd := r.object("commit", "tree "+lost+"\nauthor A <a@x> 1 +9\ncommitter A <a@x> 1 +0000\n\nm\n")
				r.write(".pit/refs/heads/main", odd+"\n")
			},
			want: func(_, _ string) []string {
				lost := strings.Repeat("1", 40)
				return []string{"\tauthor time zone \"+9\"", "\ttree: tree " + lost + " is missing"}
			},
		},
		{
			name: "時差が数字4桁でない",
			damage: func(r *repo, _, commit string) {
				tree := strings.Fields(r.ok("cat-file", "-p", commit))[1]
				r.object("commit", "tree "+tree+"\nauthor A <a@x> 1 +051800\ncommitter A <a@x> 1 +0000\n\nm\n")
				r.object("commit", "tree "+tree+"\nauthor A <a@x> 1 +0000\ncommitter A <a@x> 1 +9\n\nm\n")
			},
			want: func(_, _ string) []string {
				return []string{"\tauthor time zone \"+051800\"", "\tcommitter time zone \"+9\""}
			},
		},
		{
			name: "知らない種類のオブジェクト",
			damage: func(r *repo, _, _ string) {
				r.object("future", "x")
			},
			want: func(_, _ string) []string { return []string{"unknown object type \"future\""} },
		},
		{
			name: "オブジェクトの後ろに余計なデータがある",
			damage: func(r *repo, blob, _ string) {
				data, err := os.ReadFile(r.objectPath(blob))
				require.NoError(r.t, err)
				r.replaceObject(blob, append(data, "garbage"...))
			},
			want: func(blob, _ string) []string { return []string{blob + "\t"} },
		},
		{
			name:   "HEADが壊れた",
			damage: func(r *repo, _, _ string) { r.write(".pit/HEAD", "ref: ../outside\n") },
			want:   func(_, _ string) []string { return []string{"HEAD\t"} },
		},
		{
			name:   "知らないファイルがある",
			damage: func(r *repo, _, _ string) { r.write(".pit/objects/ce/junk", "") },
			want:   func(_, _ string) []string { return []string{"junk\tnot an object file"} },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, first, _ := twoCommitRepo(t)
			r.write("same.md", content)
			blob := r.ok("hash-object", "same.md")
			tt.damage(r, blob, first)

			res := r.run("fsck")
			assert.NotEqual(t, 0, res.code)
			assert.NotEmpty(t, res.stderr)
			for _, want := range tt.want(blob, first) {
				assert.Contains(t, res.stdout, want)
			}
			for _, line := range strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n") {
				assert.Len(t, strings.Split(line, "\t"), 2, line)
			}
		})
	}
}

func hashBytes(t *testing.T, h string) string {
	t.Helper()
	data, err := hex.DecodeString(h)
	require.NoError(t, err)
	return string(data)
}

// 古い git が作った形や、ここにないものを指すサブモジュールも、git と同じく正常とする。
func Test_Fsck_AcceptsWhatGitAccepts(t *testing.T) {
	r, first, _ := twoCommitRepo(t)
	r.write("same.md", "最初の内容\n")
	blob, tree := r.ok("hash-object", "same.md"), r.ok("write-tree")
	r.object("tree", "100664 old\x00"+hashBytes(t, blob)+"160000 sub\x00"+hashBytes(t, strings.Repeat("1", 40))+"160755 sub2\x00"+hashBytes(t, strings.Repeat("1", 40)))
	r.object("tree", "40755 dir\x00"+hashBytes(t, tree))
	r.object("commit", "tree "+tree+"\nparent "+first+"\nauthor A <a@x> 1 +2500\ncommitter A <a@x> 1 -0000\n\nm\n")
	r.git("--git-dir=.pit", "fsck")
	assert.Empty(t, r.ok("fsck"))
}

func Test_Fsck_OddTimeZoneIsNotBroken(t *testing.T) {
	r, first, _ := twoCommitRepo(t)
	tree := r.ok("write-tree")
	odd := r.object("commit", "tree "+tree+"\nparent "+first+"\nauthor A <a@x> 1 +9\ncommitter A <a@x> 1 +0000\n\nm\n")
	r.ok("update-ref", "HEAD", odd)
	assert.Equal(t, 1, strings.Count(r.run("fsck").stdout, "\n"), "読めるので、指している側までは報告しない")
}

func Test_Fsck_ReportsBrokenObjectOnce(t *testing.T) {
	r, _, _ := twoCommitRepo(t)
	r.write("same.md", "最初の内容\n")
	blob := r.ok("hash-object", "same.md")
	r.replaceObject(blob, nil)
	assert.Equal(t, 1, strings.Count("\n"+r.run("fsck").stdout, "\n"+blob+"\t"))
}

func Test_Fsck_OutsideRepository(t *testing.T) {
	r := outsideRepository(t)
	r.fails("fsck")
}

func (r *repo) replaceObject(hash string, data []byte) {
	r.t.Helper()
	path := r.objectPath(hash)
	require.NoError(r.t, os.Remove(path))
	require.NoError(r.t, os.WriteFile(path, data, 0o444))
}
