package repo

import (
	"fmt"
	"os"
	"slices"
	"strconv"
)

// SafeDirectoryEnv は、ほかの利用者が持つリポジトリを使ってよい場所を指定する環境変数。
// リポジトリの最上位の絶対パス、または全部を許す "*" を入れる。
const SafeDirectoryEnv = "PIT_SAFE_DIRECTORY"

// checkOwner は、root と pitDir の持ち主が自分であることを確かめる。
// 共有の場所に他人が .pit を置くと、その下で保存した内容を読まれたり、
// 参照の更新で自分のファイルを上書きさせられたりするため、git と同じく断る。
func checkOwner(root, pitDir string) error {
	if safe := os.Getenv(SafeDirectoryEnv); safe == "*" || safe == root {
		return nil
	}
	trusted := trustedOwners(os.Geteuid(), os.Getenv("SUDO_UID"))
	for _, path := range []string{root, pitDir} {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		uid, ok := owner(info)
		if ok && !slices.Contains(trusted, uid) {
			return fmt.Errorf("%s is owned by another user, set %s=%s if you trust it", path, SafeDirectoryEnv, root)
		}
	}
	return nil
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
