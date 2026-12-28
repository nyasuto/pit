package repo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nyasuto/pit/internal/atomicfile"
)

const defaultConfig = `[core]
	repositoryformatversion = 0
	filemode = true
	bare = false
	logallrefupdates = true
`

// Init は dir に新しいリポジトリを作る。
// 作りかけの .pit があれば、今あるものを残したまま、足りないものだけを補う。
func Init(dir string) (*Repo, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := atomicfile.MkdirAll(root); err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return nil, err
	}
	// 作ってから断ると、使えない .pit が残ってしまうので、先に確かめる
	if err := checkOwner(root); err != nil {
		return nil, err
	}
	pitDir := filepath.Join(root, DirName)
	initialized, err := isInitialized(pitDir)
	if err != nil {
		return nil, err
	}
	if initialized {
		return nil, fmt.Errorf("repository already exists at %s", pitDir)
	}

	for _, name := range []string{"objects", "refs/heads", "refs/tags"} {
		if err := atomicfile.MkdirAll(filepath.Join(pitDir, filepath.FromSlash(name))); err != nil {
			return nil, err
		}
	}
	files := []struct{ name, content string }{
		{"config", defaultConfig},
		{"description", "Unnamed repository; edit this file 'description' to name the repository.\n"},
	}
	for _, file := range files {
		path := filepath.Join(pitDir, file.name)
		if _, err := os.Lstat(path); err == nil {
			continue // 利用者が書いた設定を消さない
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err := atomicfile.Write(path, []byte(file.content), 0o666); err != nil {
			return nil, err
		}
	}
	// HEAD があれば初期化が終わったと見なすので、必ず最後に作る
	if err := atomicfile.Write(filepath.Join(pitDir, "HEAD"), []byte("ref: refs/heads/main\n"), 0o666); err != nil {
		return nil, err
	}
	return open(root)
}

// isInitialized は、pitDir の初期化が終わっているかを返す。
func isInitialized(pitDir string) (bool, error) {
	_, err := os.Stat(filepath.Join(pitDir, "HEAD"))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
