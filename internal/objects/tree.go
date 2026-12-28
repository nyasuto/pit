package objects

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/nyasuto/pit/pkg/hash"
)

type TreeEntry struct {
	Name string     // Name of the entry (file or sub-tree)
	Hash hash.SHA1  // SHA1 hash of the entry
	Mode ObjectMode // File mode (e.g., 0644 for files, 040000 for directories)
}
type Tree struct {
	Entries []TreeEntry // Entries in the tree
}

func isDirectory(mode ObjectMode) bool {
	return mode == ModeDir // 040000 in octal
}

func (t *Tree) toObject() object {
	return t.Serialize()

}
func (t *Tree) FindEntry(name string) (TreeEntry, bool) {
	for _, entry := range t.Entries {
		if entry.Name == name {
			return entry, true
		}
	}
	return TreeEntry{}, false
}
func (t *Tree) RemoveEntry(name string) bool {
	for i, entry := range t.Entries {
		if entry.Name == name {
			t.Entries = append(t.Entries[:i], t.Entries[i+1:]...)
			return true
		}
	}
	return false
}
func (t *Tree) UpdateEntry(name string, hash hash.SHA1) error {
	for i, entry := range t.Entries {
		if entry.Name == name {
			t.Entries[i].Hash = hash
			return nil
		}
	}
	return fmt.Errorf("entry %s not found", name)
}
func NewTree() *Tree {
	return &Tree{
		Entries: []TreeEntry{},
	}
}

func (entry TreeEntry) validate() error {
	if entry.Name == "" {
		return fmt.Errorf("entry name cannot be empty")
	}
	if entry.Hash == (hash.SHA1{}) {
		return fmt.Errorf("entry hash cannot be empty")
	}
	if entry.Mode == 0 {
		return fmt.Errorf("entry mode cannot be zero")
	}
	return nil
}

func (t *Tree) AddEntry(entry TreeEntry) error {
	if err := entry.validate(); err != nil {
		return err
	}
	// Check for duplicate entries
	_, find := t.FindEntry(entry.Name)
	if find {
		return fmt.Errorf("entry %s already exists", entry.Name)
	}
	t.Entries = append(t.Entries, entry)
	return nil
}

// NewTree creates a new tree object from the provided entries.
func (t *Tree) Serialize() object {
	entries := t.Entries
	// エントリのソート（Git仕様に準拠）
	sort.Slice(entries, func(i, j int) bool {
		nameI := entries[i].Name
		nameJ := entries[j].Name
		if isDirectory(entries[i].Mode) {
			nameI += "/"
		}
		if isDirectory(entries[j].Mode) {
			nameJ += "/"
		}
		return nameI < nameJ
	})

	var buf bytes.Buffer
	for _, entry := range entries {

		fmt.Fprintf(&buf, "%o %s", entry.Mode, entry.Name)
		buf.WriteByte(0) // Null byte to separate entries
		buf.Write(entry.Hash.Bytes())
	}

	return New(ObjectTypeTree, buf.Bytes())

}

// ParseTree は Serialize の逆で、ヘッダーを除いたtreeの中身を読み取る。
func ParseTree(content []byte) (*Tree, error) {
	tree := NewTree()
	// AddEntry は足すたびに全部と比べるので、項目の多い tree では時間がかかりすぎる
	seen := map[string]bool{}
	for len(content) > 0 {
		// "モード 名前\0ハッシュ（20バイト）" の繰り返し
		modeText, rest, ok := bytes.Cut(content, []byte(" "))
		if !ok {
			return nil, errors.New("invalid tree: no mode")
		}
		mode, err := strconv.ParseUint(string(modeText), 8, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid tree: mode %q", modeText)
		}
		name, rest, ok := bytes.Cut(rest, []byte{0})
		if !ok || len(rest) < len(hash.SHA1{}) {
			return nil, errors.New("invalid tree: entry is cut off")
		}
		h, err := hash.FromBytes(rest[:len(hash.SHA1{})])
		if err != nil {
			return nil, err
		}
		entry := TreeEntry{Name: string(name), Hash: h, Mode: ObjectMode(mode)}
		if err := entry.validate(); err != nil {
			return nil, fmt.Errorf("invalid tree: %w", err)
		}
		if seen[entry.Name] {
			return nil, fmt.Errorf("invalid tree: entry %q is duplicated", entry.Name)
		}
		seen[entry.Name] = true
		tree.Entries = append(tree.Entries, entry)
		content = rest[len(hash.SHA1{}):]
	}
	return tree, nil
}
