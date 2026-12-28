// Package worktree は、作業ツリーのファイルを git のオブジェクトに変える。
//
// パスではなく os.Root（開いたディレクトリ）から読む。パスで読むと、途中のディレクトリが
// 処理中にシンボリックリンクへ入れ替わったときに、リポジトリの外のファイルを取り込んでしまう。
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

// readDir は、dir の中にある名前のうち、記録の対象になるものを返す。
// 種類は返さない。使うまでに入れ替わることがあるので、使う直前に Lstat で調べること。
func readDir(dir *os.Root) ([]string, error) {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if name := entry.Name(); name != repo.DirName && name != ".git" {
			names = append(names, name)
		}
	}
	return names, nil
}

// ReadFile は dir にある name のファイルを、blob の内容とモードとして読む。保存はしない。
// ソケットなど、git が記録しない種類のファイルでは ok が false になる。
// ディレクトリはエラーにする。飛ばしてよいものと間違えると、中身が記録から抜けるため。
func ReadFile(dir *os.Root, name string) (content []byte, mode objects.ObjectMode, ok bool, err error) {
	info, err := dir.Lstat(name)
	if err != nil {
		return nil, 0, false, err
	}
	switch {
	case info.IsDir():
		return nil, 0, false, fmt.Errorf("%s is a directory", name)
	case info.Mode()&fs.ModeSymlink != 0:
		// シンボリックリンクは、リンク先のパスそのものを内容にする
		target, err := dir.Readlink(name)
		if err != nil {
			return nil, 0, false, err
		}
		return []byte(target), objects.ModeSymlink, true, nil
	case info.Mode().IsRegular():
		content, err := dir.ReadFile(name)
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
	root, err := os.OpenRoot(dir)
	if err != nil {
		return hash.SHA1{}, err
	}
	defer func() { _ = root.Close() }() // 読むだけなので、閉じるときのエラーは結果に関係ない
	tree, err := saveEntries(store, root)
	if err != nil {
		return hash.SHA1{}, err
	}
	return saveTree(store, tree, dir)
}

// saveEntries は dir の中にあるものをすべて保存し、それを並べた、まだ保存していない tree を返す。
func saveEntries(store *objects.Store, dir *os.Root) (*objects.Tree, error) {
	names, err := readDir(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to read %q: %w", dir.Name(), err)
	}
	tree := objects.NewTree()
	for _, name := range names {
		entry, ok, err := writeEntry(store, dir, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if err := tree.AddEntry(entry); err != nil {
			return nil, fmt.Errorf("failed to add %q: %w", filepath.Join(dir.Name(), name), err)
		}
	}
	return tree, nil
}

func saveTree(store *objects.Store, tree *objects.Tree, path string) (hash.SHA1, error) {
	obj := tree.Serialize()
	if err := store.Write(obj); err != nil {
		return hash.SHA1{}, fmt.Errorf("failed to write tree %q: %w", path, err)
	}
	return obj.Hash, nil
}

// writeEntry は dir にある name のファイルかディレクトリを保存し、dir の tree に入れる項目を返す。
// tree に入れないものなら ok が false になる。
func writeEntry(store *objects.Store, dir *os.Root, name string) (entry objects.TreeEntry, ok bool, err error) {
	path := filepath.Join(dir.Name(), name) // エラーに書くためだけのパス
	info, err := dir.Lstat(name)
	if err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to read %q: %w", path, err)
	}
	if info.IsDir() {
		sub, err := dir.OpenRoot(name)
		if err != nil {
			return objects.TreeEntry{}, false, fmt.Errorf("failed to read %q: %w", path, err)
		}
		defer func() { _ = sub.Close() }()
		tree, err := saveEntries(store, sub)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		if len(tree.Entries) == 0 {
			return objects.TreeEntry{}, false, nil // git は空のディレクトリを記録しない
		}
		h, err := saveTree(store, tree, path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		return objects.TreeEntry{Name: name, Hash: h, Mode: objects.ModeDir}, true, nil
	}

	content, mode, ok, err := ReadFile(dir, name)
	if err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to read %q: %w", path, err)
	}
	if !ok {
		return objects.TreeEntry{}, false, nil
	}
	blob := objects.NewBlob(content)
	if err := store.Write(blob); err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to write blob %q: %w", path, err)
	}
	return objects.TreeEntry{Name: name, Hash: blob.Hash, Mode: mode}, true, nil
}
