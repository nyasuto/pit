// Package atomicfile は、途中で落ちても壊れたファイルを残さない書き込みを提供する。
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
)

// TempPrefix は書き込み途中のファイル名の先頭。
// 強制終了で残ることがあるので、一覧を作る側はこの名前を無視する。
const TempPrefix = ".tmp-"

// Write は一時ファイルに書いてディスクに届けてから、path に名前を変える。
// path には、古い内容か新しい内容のどちらかが必ず丸ごと入っている。
// 電源が落ちても残るように、内容、名前の順に同期する。この順番はテストでは確かめられない
// （強制終了のテストでは、同期しなくても OS が書き終える）ので、変えるときは注意すること。
// 権限は os.WriteFile と同じく、perm から umask を除いたものになる。
func Write(path string, data []byte, perm fs.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := MkdirAll(dir); err != nil {
		return err
	}

	tmp, err := createTemp(dir, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	// 名前の変更は、ディレクトリを同期して初めてディスクに残る
	return syncDir(dir)
}

// createTemp は dir に、まだない名前のファイルを作る。
// os.CreateTemp は権限を選べず、後から Chmod すると umask が効かないので使わない。
func createTemp(dir string, perm fs.FileMode) (*os.File, error) {
	for {
		name := filepath.Join(dir, fmt.Sprintf("%s%016x", TempPrefix, rand.Uint64()))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if !errors.Is(err, fs.ErrExist) {
			return f, err
		}
	}
}

// MkdirAll は dir を作り、作ったことを親ディレクトリにも同期する。
// 権限は umask だけで決まる。
func MkdirAll(dir string) error {
	_, err := os.Stat(dir)
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := MkdirAll(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o777); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return syncDir(parent)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if errors.Is(err, fs.ErrPermission) {
		return nil // 書けても読めないディレクトリは、開けないので同期できない
	}
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
