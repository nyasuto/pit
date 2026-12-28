package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
)

// write-tree command
type WriteTreeCmd struct {
}

func (cmd *WriteTreeCmd) Validate() error {

	return nil
}

func (cmd *WriteTreeCmd) Run() error {
	if err := cmd.Validate(); err != nil {
		return err
	}

	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	// どこで実行しても、git と同じくリポジトリ全体を対象にする
	tree, err := buildTreeFromDirectory(r.Objects, r.Root)
	if err != nil {
		return err
	}

	treeObj := tree.Serialize()
	if err := r.Objects.Write(treeObj); err != nil {
		return fmt.Errorf("failed to write tree: %w", err)
	}
	return printLine(treeObj.Hash)
}

func shouldIgnore(name string) bool {
	return name == repo.DirName || name == ".git" // シンプルに.pitを無視
}

func buildTreeFromDirectory(store *objects.Store, path string) (*objects.Tree, error) {
	tree := objects.NewTree()

	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if shouldIgnore(entry.Name()) {
			continue // .pitをスキップ
		}
		treeEntry, ok, err := writeEntry(store, filepath.Join(path, entry.Name()), entry)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if err := tree.AddEntry(treeEntry); err != nil {
			return nil, fmt.Errorf("failed to add %q: %w", filepath.Join(path, entry.Name()), err)
		}
	}

	return tree, nil
}

// writeEntry はファイルやディレクトリを保存し、親treeに入れる項目を返す。
// ソケットなど、Gitが管理しない種類のファイルでは ok が false になる。
func writeEntry(store *objects.Store, path string, entry os.DirEntry) (result objects.TreeEntry, ok bool, err error) {
	info, err := entry.Info()
	if err != nil {
		return objects.TreeEntry{}, false, err
	}

	if info.IsDir() {
		// サブディレクトリを再帰処理して、サブtreeとして保存
		subTree, err := buildTreeFromDirectory(store, path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		subTreeObj := subTree.Serialize()
		if err := store.Write(subTreeObj); err != nil {
			return objects.TreeEntry{}, false, fmt.Errorf("failed to write tree %q: %w", path, err)
		}
		return objects.TreeEntry{Name: entry.Name(), Hash: subTreeObj.Hash, Mode: objects.ModeDir}, true, nil
	}

	var data []byte
	var mode objects.ObjectMode
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		// シンボリックリンクは、リンク先のパスそのものを内容にする
		target, err := os.Readlink(path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		data, mode = []byte(target), objects.ModeSymlink
	case info.Mode().IsRegular():
		data, err = os.ReadFile(path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		mode = objects.ModeFile
		if info.Mode()&0o100 != 0 {
			mode = objects.ModeExecutable
		}
	default:
		return objects.TreeEntry{}, false, nil
	}

	blob := objects.NewBlob(data)
	if err := store.Write(blob); err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to write blob %q: %w", path, err)
	}
	return objects.TreeEntry{Name: entry.Name(), Hash: blob.Hash, Mode: mode}, true, nil
}
