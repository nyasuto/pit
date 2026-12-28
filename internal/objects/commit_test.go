package objects

import (
	"strings"
	"testing"

	"github.com/nyasuto/pit/pkg/hash"
)

func Test_NewCommit(t *testing.T) {
	treeHash := hash.SHA1{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f}
	parentHash := hash.SHA1{0xf1, 0xf2, 0xf3}
	commit := NewCommit(treeHash, []hash.SHA1{parentHash}, NewPerson("Jane Doe", "jane@example.com"), "Initial commit")

	if commit.Tree != treeHash {
		t.Errorf("Expected tree hash %s, got %s", treeHash.String(), commit.Tree.String())
	}

	if len(commit.Parents) != 1 || commit.Parents[0] != parentHash {
		t.Errorf("Expected parent hash %s, got %v", parentHash, commit.Parents)
	}

	if commit.Author.Name != "Jane Doe" || commit.Author.Email != "jane@example.com" {
		t.Errorf("Unexpected author %s", commit.Author)
	}

	if commit.Committer != commit.Author {
		t.Errorf("Expected committer %s, got %s", commit.Author, commit.Committer)
	}

	if commit.Message != "Initial commit\n" {
		t.Errorf("Expected message to end with a newline, got %q", commit.Message)
	}

	obj := commit.ToObject()
	if obj.Type != ObjectTypeCommit {
		t.Errorf("Expected object type %s, got %s", ObjectTypeCommit, obj.Type)
	}
}

func Test_SerializeCommit(t *testing.T) {
	treeHash := hash.SHA1{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f}
	commit := NewCommit(treeHash, nil, NewPerson("Test Author", "test@example.com"), "Test commit")

	// シリアライズされたデータを取得
	data := commit.Serialize()
	dataStr := string(data)

	// 各行を個別に検証
	if !strings.Contains(dataStr, "tree "+treeHash.String()) {
		t.Error("Missing tree line")
	}

	if !strings.Contains(dataStr, "author Test Author <test@example.com>") {
		t.Error("Missing author line")
	}

	if !strings.Contains(dataStr, "committer Test Author <test@example.com>") {
		t.Error("Missing committer line")
	}

	if !strings.Contains(dataStr, "Test commit") {
		t.Error("Missing commit message")
	}

	// tree行が最初に来ることを確認
	if !strings.HasPrefix(dataStr, "tree "+treeHash.String()+"\n") {
		t.Error("Tree line should be first")
	}
}
