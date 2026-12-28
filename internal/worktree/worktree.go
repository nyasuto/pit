// Package worktree は、作業ツリーのファイルを git のオブジェクトに変える。
package worktree

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/pkg/hash"
)

// Ignored は、記録の対象にしない名前かを返す。
func Ignored(name string) bool {
	return name == repo.DirName || name == ".git"
}

// ReadFile は path のファイルを、blob の内容とモードとして読む。保存はしない。
// ソケットなど、git が記録しない種類のファイルでは ok が false になる。
func ReadFile(path string) (content []byte, mode objects.ObjectMode, ok bool, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, false, err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		// シンボリックリンクは、リンク先のパスそのものを内容にする
		target, err := os.Readlink(path)
		if err != nil {
			return nil, 0, false, err
		}
		return []byte(target), objects.ModeSymlink, true, nil
	case info.Mode().IsRegular():
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, 0, false, err
		}
		if info.Mode()&0o100 != 0 {
			return content, objects.ModeExecutable, true, nil
		}
		return content, objects.ModeFile, true, nil
	default:
		return nil, 0, false, nil
	}
}

// WriteTree は dir 以下のファイルをすべて store に保存し、dir の tree のハッシュを返す。
func WriteTree(store *objects.Store, dir string) (hash.SHA1, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return hash.SHA1{}, err
	}
	tree := objects.NewTree()
	for _, entry := range entries {
		if Ignored(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		treeEntry, ok, err := writeEntry(store, path, entry)
		if err != nil {
			return hash.SHA1{}, err
		}
		if !ok {
			continue
		}
		if err := tree.AddEntry(treeEntry); err != nil {
			return hash.SHA1{}, fmt.Errorf("failed to add %q: %w", path, err)
		}
	}

	obj := tree.Serialize()
	if err := store.Write(obj); err != nil {
		return hash.SHA1{}, fmt.Errorf("failed to write tree %q: %w", dir, err)
	}
	return obj.Hash, nil
}

// writeEntry は path のファイルかディレクトリを保存し、親の tree に入れる項目を返す。
func writeEntry(store *objects.Store, path string, entry fs.DirEntry) (result objects.TreeEntry, ok bool, err error) {
	if entry.IsDir() {
		h, err := WriteTree(store, path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		return objects.TreeEntry{Name: entry.Name(), Hash: h, Mode: objects.ModeDir}, true, nil
	}

	content, mode, ok, err := ReadFile(path)
	if err != nil || !ok {
		return objects.TreeEntry{}, false, err
	}
	blob := objects.NewBlob(content)
	if err := store.Write(blob); err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to write blob %q: %w", path, err)
	}
	return objects.TreeEntry{Name: entry.Name(), Hash: blob.Hash, Mode: mode}, true, nil
}
