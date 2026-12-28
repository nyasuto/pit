package repo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

// SafeDirectoryEnv は、ほかの利用者が持つリポジトリを使ってよい場所を指定する環境変数。
// リポジトリの最上位の絶対パス、または全部を許す "*" を入れる。
const SafeDirectoryEnv = "PIT_SAFE_DIRECTORY"

// checkOwner は、root と、その中に .pit があれば .pit の持ち主が、自分であることを確かめる。
// 共有の場所に他人が .pit を置くと、その下で保存した内容を読まれたり、
// 参照の更新で自分のファイルを上書きさせられたりするため、git と同じく断る。
func checkOwner(root string) error {
	if safe := os.Getenv(SafeDirectoryEnv); safe == "*" || safe == root {
		return nil
	}
	trusted := trustedOwners(os.Geteuid(), os.Getenv("SUDO_UID"))
	check := func(path string, stat func(string) (fs.FileInfo, error)) error {
		info, err := stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // init の前なら .pit はまだない
		}
		if err != nil {
			return err
		}
		if uid, ok := owner(info); ok && !slices.Contains(trusted, uid) {
			return fmt.Errorf("%s is owned by another user, set %s=%s if you trust it", path, SafeDirectoryEnv, root)
		}
		return nil
	}

	pitDir := filepath.Join(root, DirName)
	if err := check(root, os.Stat); err != nil {
		return err
	}
	// .pit がリンクのとき、先だけを見ると、他人が置いた「自分のディレクトリへのリンク」を信用してしまう
	if err := check(pitDir, os.Lstat); err != nil {
		return err
	}
	return check(pitDir, os.Stat)
}

// trustedOwners は、持ち主として信用する利用者の番号を返す。
// sudo で動かしているときは、sudo を実行した人も含める。
func trustedOwners(euid int, sudoUID string) []int {
	trusted := []int{euid}
	if uid, err := strconv.Atoi(sudoUID); err == nil && euid == 0 {
		trusted = append(trusted, uid)
	}
	return trusted
}
