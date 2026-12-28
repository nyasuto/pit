package objects

import (
	"strings"
	"testing"
	"time"

	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

func newTestCommit(t *testing.T, message string) *Commit {
	t.Helper()
	tree, err := hash.Parse(emptyTree)
	require.NoError(t, err)
	return NewCommit(tree, nil, Person{
		Name:     "山田 太郎",
		Email:    "taro@example.com",
		When:     time.Unix(1798427849, 0),
		TimeZone: "+0900",
	}, message)
}

func Test_ParseCommit(t *testing.T) {
	commit := newTestCommit(t, "題名\n\n本文\n")
	got, err := ParseCommit(commit.Serialize())
	require.NoError(t, err)
	assert.Equal(t, commit.Tree, got.Tree)
	assert.Empty(t, got.Parents)
	assert.Equal(t, commit.Message, got.Message)
	assert.Equal(t, commit.Author.Name, got.Author.Name)
	assert.Equal(t, commit.Author.Email, got.Author.Email)
	assert.Equal(t, "2026-12-28T12:17:29+09:00", got.Author.ISODate())
}

// 読んで書き直したときに、知らない情報が黙って消えないことを確かめる。
func Test_ParseCommit_RoundTrip(t *testing.T) {
	const (
		tree    = "tree " + emptyTree + "\n"
		parent1 = "parent ce013625030ba8dba906f756967f9e9ca394464a\n"
		parent2 = "parent e69de29bb2d1d6434b8b29ae775ad8c2e48c5391\n"
		author  = "author A <a@x> 1 +0900\n"
		commit  = "committer B <b@x> 2 -0330\n"
	)
	tests := []struct {
		name    string
		content string
		parents int
	}{
		{"最初のコミット", tree + author + commit + "\nm\n", 0},
		{"親が1つ", tree + parent1 + author + commit + "\nm\n", 1},
		{"マージ", tree + parent1 + parent2 + author + commit + "\nm\n", 2},
		{"ほかのヘッダー", tree + author + commit + "encoding EUC-JP\ngpgsig -----BEGIN\n \n abc\n -----END\n\nm\n", 0},
		{"改行で終わらないメッセージ", tree + author + commit + "\nm", 0},
		{"空のメッセージ", tree + author + commit + "\n", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCommit([]byte(tt.content))
			require.NoError(t, err)
			assert.Len(t, got.Parents, tt.parents)
			assert.Equal(t, "A", got.Author.Name)
			assert.Equal(t, "B", got.Committer.Name)
			assert.Equal(t, tt.content, string(got.Serialize()))
		})
	}
}

func Test_ParseCommit_Errors(t *testing.T) {
	const (
		tree   = "tree " + emptyTree + "\n"
		parent = "parent ce013625030ba8dba906f756967f9e9ca394464a\n"
		author = "author A <a@x> 1 +0000\n"
		commit = "committer A <a@x> 1 +0000\n"
	)
	tests := []struct {
		name    string
		content string
	}{
		{"空", ""},
		{"時差に符号がない", tree + "author A <a@x> 1 0900\n" + commit + "\nm\n"},
		{"時差が数でない", tree + "author A <a@x> 1 abc\n" + commit + "\nm\n"},
		{"時差の後ろに文字がある", tree + "author A <a@x> 1 +0900x\n" + commit + "\nm\n"},
		{"時差が長すぎる", tree + "author A <a@x> 1 +123456789\n" + commit + "\nm\n"},
		{"ヘッダーの途中で切れている", tree + author + strings.TrimSuffix(commit, "\n")},
		{"treeがない", author + commit + "\nm\n"},
		{"treeのハッシュが短い", "tree 4b825d\n" + author + commit + "\nm\n"},
		{"authorがない", tree + commit + "\nm\n"},
		{"committerがない", tree + author + "\nm\n"},
		{"authorに日時がない", tree + "author A <a@x>\n" + commit + "\nm\n"},
		{"authorの日時が数字でない", tree + "author A <a@x> now +0000\n" + commit + "\nm\n"},
		{"親がauthorの後にある", tree + author + parent + commit + "\nm\n"},
		{"親のハッシュが短い", tree + "parent ce01\n" + author + commit + "\nm\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCommit([]byte(tt.content))
			assert.Error(t, err)
		})
	}
}

func Test_NewCommit_TrailingNewline(t *testing.T) {
	with := newTestCommit(t, "m\n").Serialize()
	without := newTestCommit(t, "m").Serialize()
	assert.Equal(t, with, without)
}

func Test_CommitValidate(t *testing.T) {
	assert.NoError(t, newTestCommit(t, "m").Validate())

	tests := []struct {
		name   string
		change func(c *Commit)
	}{
		{"treeがない", func(c *Commit) { c.Tree = hash.SHA1{} }},
		{"名前が空", func(c *Commit) { c.Author.Name = " " }},
		{"メールが空", func(c *Commit) { c.Author.Email = "" }},
		{"時差がない", func(c *Commit) { c.Author.TimeZone = "" }},
		{"committerの時差が数字4桁でない", func(c *Commit) { c.Committer.TimeZone = "+9" }},
		{"名前に山括弧", func(c *Commit) { c.Author.Name = "A <B" }},
		{"名前にNUL", func(c *Commit) { c.Author.Name = "A\x00B" }},
		{"committerの名前に改行", func(c *Commit) { c.Committer.Name = "A\nB" }},
		{"名前に改行", func(c *Commit) { c.Author.Name = "A\nB" }},
		{"committerに改行", func(c *Commit) { c.Committer.Name = "A\nB" }},
		{"メールに山括弧", func(c *Commit) { c.Author.Email = "a>b" }},
		{"メッセージが空", func(c *Commit) { c.Message = "\n" }},
		{"メッセージにNUL", func(c *Commit) { c.Message = "a\x00b" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commit := newTestCommit(t, "m")
			tt.change(commit)
			assert.Error(t, commit.Validate())
		})
	}
}

func Test_CommitSubject(t *testing.T) {
	tests := []struct {
		message string
		want    string
	}{
		{"題名\n", "題名"},
		{"\n\n題名\n\n本文\n", "題名"},
		{"1行目\n2行目\n\n本文\n", "1行目 2行目"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, newTestCommit(t, tt.message).Subject())
	}
}
