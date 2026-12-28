// Package repo は、リポジトリの場所を決め、その中の保存先をまとめて渡す。
package repo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/refs"
)

// DirName は、リポジトリの情報を置くディレクトリの名前。
const DirName = ".pit"

// ErrNotFound は、リポジトリの中にいないことを表す。
var ErrNotFound = errors.New("not a pit repository (or any of the parent directories)")

// Repo は1つのリポジトリ。
type Repo struct {
	// Root は作業ツリーの最上位（.pit があるディレクトリ）の絶対パス。
	// シンボリックリンクは解決済みなので、利用者が渡したパスと比べるときは、そちらも解決する。
	Root    string
	Objects *objects.Store
	Refs    *refs.Store
}

// Find は、start から親へさかのぼって .pit を探す。
func Find(start string) (*Repo, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return nil, err
	}
	// git と同じく、シンボリックリンクをたどった先の親を探す
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	for {
		_, err := os.Stat(filepath.Join(dir, DirName))
		if err == nil {
			return open(dir)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, ErrNotFound
		}
		dir = parent
	}
}

// open は root のリポジトリを使えるようにする。
func open(root string) (*Repo, error) {
	pitDir := filepath.Join(root, DirName)
	if err := checkOwner(root, pitDir); err != nil {
		return nil, err
	}
	// 作りかけの .pit を飛ばして親を使うと、思わぬリポジトリに保存するので、ここで止める
	initialized, err := isInitialized(pitDir)
	if err != nil {
		return nil, err
	}
	if !initialized {
		return nil, fmt.Errorf("%s is incomplete (no HEAD): remove it if it was left by mistake, or run 'pit init' in %s to make it a repository", pitDir, root)
	}
	store := objects.NewStore(filepath.Join(pitDir, "objects"))
	return &Repo{Root: root, Objects: store, Refs: refs.NewStore(pitDir, store)}, nil
}
