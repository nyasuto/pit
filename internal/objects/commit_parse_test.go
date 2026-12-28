package objects

import (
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
	commit := NewCommit(tree, message)
	commit.Author = Person{
		Name:     "山田 太郎",
		Email:    "taro@example.com",
		When:     time.Unix(1798427849, 0),
		TimeZone: "+0900",
	}
	return commit
}

func Test_ParseCommit_RoundTrip(t *testing.T) {
	parent, err := hash.Parse("ce013625030ba8dba906f756967f9e9ca394464a")
	require.NoError(t, err)

	for _, withParent := range []bool{false, true} {
		commit := newTestCommit(t, "題名\n\n本文\n")
		if withParent {
			commit.Parents = &parent
		}

		got, err := ParseCommit(commit.Serialize())
		require.NoError(t, err)
		assert.Equal(t, commit.Tree, got.Tree)
		assert.Equal(t, commit.Parents, got.Parents)
		assert.Equal(t, commit.Message, got.Message)
		assert.Equal(t, commit.Author.Name, got.Author.Name)
		assert.Equal(t, commit.Author.Email, got.Author.Email)
		assert.Equal(t, "2026-12-28T12:17:29+09:00", got.Author.When.Format(time.RFC3339))
		assert.Equal(t, commit.Serialize(), got.Serialize())
	}
}

func Test_ParseCommit_Errors(t *testing.T) {
	const (
		tree   = "tree " + emptyTree + "\n"
		parent = "parent ce013625030ba8dba906f756967f9e9ca394464a\n"
		author = "author A <a@x> 1 +0000\n"
	)
	tests := []struct {
		name    string
		content string
	}{
		{"空", ""},
		{"メッセージの前の空行がない", tree + author},
		{"treeがない", author + "\nm\n"},
		{"treeのハッシュが短い", "tree 4b825d\n" + author + "\nm\n"},
		{"authorがない", tree + "\nm\n"},
		{"authorに日時がない", tree + "author A <a@x>\n\nm\n"},
		{"authorの日時が数字でない", tree + "author A <a@x> now +0000\n\nm\n"},
		{"親が2つ", tree + parent + parent + author + "\nm\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseCommit([]byte(tt.content))
			assert.Error(t, err)
		})
	}
}

func Test_CommitSerialize_TrailingNewline(t *testing.T) {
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
		{"名前に改行", func(c *Commit) { c.Author.Name = "A\nB" }},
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
