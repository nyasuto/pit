//go:build !unix

package repo

import "io/fs"

// owner は、持ち主を番号で調べられない OS では ok を false にする。
func owner(fs.FileInfo) (uid int, ok bool) {
	return 0, false
}
