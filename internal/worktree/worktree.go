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

// readDir は、dir の中にある名前のうち、記録の対象になるものを返す。
// 種類は返さない。使うまでに入れ替わることがあるので、使う直前に Lstat で調べること。
func readDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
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

// ReadFile は path のファイルを、blob の内容とモードとして読む。保存はしない。
// ソケットなど、git が記録しない種類のファイルでは ok が false になる。
// ディレクトリはエラーにする。飛ばしてよいものと間違えると、中身が記録から抜けるため。
func ReadFile(path string) (content []byte, mode objects.ObjectMode, ok bool, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, 0, false, err
	}
	switch {
	case info.IsDir():
		return nil, 0, false, fmt.Errorf("%s is a directory", path)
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
	names, err := readDir(dir)
	if err != nil {
		return hash.SHA1{}, err
	}
	tree := objects.NewTree()
	for _, name := range names {
		path := filepath.Join(dir, name)
		entry, ok, err := writeEntry(store, path)
		if err != nil {
			return hash.SHA1{}, err
		}
		if !ok {
			continue
		}
		if err := tree.AddEntry(entry); err != nil {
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
func writeEntry(store *objects.Store, path string) (entry objects.TreeEntry, ok bool, err error) {
	name := filepath.Base(path)
	info, err := os.Lstat(path)
	if err != nil {
		return objects.TreeEntry{}, false, err
	}
	if info.IsDir() {
		h, err := WriteTree(store, path)
		if err != nil {
			return objects.TreeEntry{}, false, err
		}
		return objects.TreeEntry{Name: name, Hash: h, Mode: objects.ModeDir}, true, nil
	}

	content, mode, ok, err := ReadFile(path)
	if err != nil || !ok {
		return objects.TreeEntry{}, false, err
	}
	blob := objects.NewBlob(content)
	if err := store.Write(blob); err != nil {
		return objects.TreeEntry{}, false, fmt.Errorf("failed to write blob %q: %w", path, err)
	}
	return objects.TreeEntry{Name: name, Hash: blob.Hash, Mode: mode}, true, nil
}
