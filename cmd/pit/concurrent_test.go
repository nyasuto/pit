//go:build unix

package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fsck が一覧を読んだあとに、ほかのコマンドが保存しても、「ない」と報告しない。
func Test_Fsck_WhileSaving(t *testing.T) {
	for _, ref := range []string{"refs/heads/main", "HEAD"} {
		t.Run(ref, func(t *testing.T) {
			res, _, _ := fsckWhileSaving(t, ref, true)
			assert.Equal(t, result{}, res)

			res, docs, blob := fsckWhileSaving(t, ref, false)
			assert.Equal(t, docs+"\tentry \"1.md\": blob "+blob+" is missing\n", res.stdout, "増えたものの先も調べる")
			assert.NotEqual(t, 0, res.code)
		})
	}
}

// fsckWhileSaving は、fsck が一覧を読んでから中身を読むまでの間に、コミットを1つ増やして ref に入れる。
// complete でなければ、そのコミットの blob が1つ欠けている。
func fsckWhileSaving(t *testing.T, ref string, complete bool) (res result, docs, blob string) {
	t.Helper()
	r, first, second := twoCommitRepo(t)
	r.write("docs/1.md", "あとから保存する内容\n")
	tree := r.ok("write-tree")
	later := r.ok("commit-tree", tree, "-p", second, "-m", "あとから保存する")
	blob = r.ok("hash-object", "docs/1.md")
	docs = r.git("--git-dir=.pit", "rev-parse", later+":docs")

	// 新しいコミットとその先は、一覧を読むときにはまだなく、参照からしか見つからない
	saved := map[string][]byte{}
	for _, h := range []string{blob, docs, tree, later} {
		data, err := os.ReadFile(r.objectPath(h))
		require.NoError(t, err)
		require.NoError(t, os.Remove(r.objectPath(h)))
		saved[h] = data
	}

	resume := r.pauseWhenReading(first, "fsck")
	return resume(func() {
		for h, data := range saved {
			if h != blob || complete {
				require.NoError(t, os.WriteFile(r.objectPath(h), data, 0o444))
			}
		}
		r.write(".pit/"+ref, later+"\n")
	}), docs, blob
}

// pauseWhenReading は pit を始め、オブジェクト h を読むところで止める。
// 返す関数は、止まっている間に change を呼んでから、最後まで進める。
// pit が h を読まずに終わったり、2回読んだりしたときは、待ち続けずに失敗する。
func (r *repo) pauseWhenReading(h string, args ...string) (resume func(change func()) result) {
	r.t.Helper()
	path := r.objectPath(h)
	data, err := os.ReadFile(path)
	require.NoError(r.t, err)
	require.NoError(r.t, os.Remove(path))
	// 名前付きパイプを読む側は、こちらが書き込んで閉じるまで止まる
	require.NoError(r.t, syscall.Mkfifo(path, 0o644))

	ctx, cancel := context.WithTimeout(r.t.Context(), 20*time.Second)
	r.t.Cleanup(cancel)
	pit := r.command(args...)
	cmd := exec.CommandContext(ctx, pit.Path, pit.Args[1:]...)
	cmd.Dir, cmd.Env = pit.Dir, pit.Env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	require.NoError(r.t, cmd.Start())

	// O_NONBLOCK を付けると、読む側が開くまでは待たずに ENXIO になる
	var pipe *os.File
	require.Eventually(r.t, func() bool {
		pipe, err = os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		return err == nil
	}, 10*time.Second, time.Millisecond, "pit %v が %s を読まない", args, h)
	return func(change func()) result {
		r.t.Helper()
		change()
		_, err := pipe.Write(data)
		require.NoError(r.t, err)
		require.NoError(r.t, pipe.Close())
		_ = cmd.Wait() // 失敗は終了コードで分かる
		require.NoError(r.t, ctx.Err(), "pit %v が終わらない", args)
		return result{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
	}
}
