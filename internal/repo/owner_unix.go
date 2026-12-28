//go:build unix

package repo

import (
	"io/fs"
	"syscall"
)

// owner はファイルの持ち主の番号を返す。
func owner(info fs.FileInfo) (uid int, ok bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(stat.Uid), true
}
