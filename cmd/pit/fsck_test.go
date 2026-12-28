package main

import (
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
