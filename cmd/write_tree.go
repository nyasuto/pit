package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/nyasuto/pit/internal/objects"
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

	tree, err := buildTreeFromDirectory(".")
	if err != nil {
		return err
	}

	treeObj := tree.Serialize()
	_, err = objects.Write(treeObj)
	if err != nil {
		return err
	}

	fmt.Println(treeObj.Hash.String())

	return nil

}

func shouldIgnore(name string) bool {
	return name == ".pit" || name == ".git" // シンプルに.pitを無視
}

func buildTreeFromDirectory(path string) (*objects.Tree, error) {
	tree := objects.NewTree()

	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if shouldIgnore(entry.Name()) {
			continue // .pitをスキップ
		}
		treeEntry, ok, err := writeEntry(filepath.Join(path, entry.Name()), entry)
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
func writeEntry(path string, entry os.DirEntry) (result objects.TreeEntry, ok bool, err error) {
	info, err := entry.Info()
	if err != nil {
		return objects.TreeEntry{}, false, err
	}

	if info.IsDir() {
		// サブディレクトリを再帰処理して、サブtreeとして保存
		subTree, err := buildTreeFromDirectory(path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		subTreeObj := subTree.Serialize()
		if _, err := objects.Write(subTreeObj); err != nil {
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
	if _, err := objects.Write(blob); err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to write blob %q: %w", path, err)
	}
	return objects.TreeEntry{Name: entry.Name(), Hash: blob.Hash, Mode: mode}, true, nil
}
