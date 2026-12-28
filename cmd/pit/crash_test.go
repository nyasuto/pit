package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	crashRounds   = 40
	crashArticles = 100
)

// 保存や参照の更新を途中で強制終了しても、保管済みの内容と履歴が壊れず、
// 同じ操作をやり直せば続きから進められることを確かめる。
func Test_Crash_KeepsStoreIntact(t *testing.T) {
	r, _, head := newspaper(t)

	// 途中のさまざまな時点で止められるように、最後まで動いたときの時間を測る
	writeArticles(r, "計測")
	start := time.Now()
	tree := r.ok("write-tree")
	writeTime := time.Since(start)
	commit := r.ok("commit-tree", tree, "-p", head, "-m", "計測")
	// 1回だけ測ると、たまたま遅かったときに、毎回終わってから止めることになる
	updateTime := time.Hour
	for range 5 {
		start = time.Now()
		r.ok("update-ref", "refs/heads/main", commit)
		updateTime = min(updateTime, time.Since(start))
	}
	head = commit

	var writeKilled, updateKilled int
	for round := range crashRounds {
		at := func(total time.Duration) time.Duration {
			return total * time.Duration(round+1) / crashRounds
		}
		writeArticles(r, fmt.Sprintf("第%d号", round))

		if r.kill(at(writeTime), "write-tree") {
			writeKilled++
		}
		require.Empty(t, r.ok("fsck"), "write-tree の強制終了後 (%d回目)", round)
		require.Equal(t, head, r.ok("rev-parse", "main"))

		next := r.ok("commit-tree", r.ok("write-tree"), "-p", head, "-m", fmt.Sprintf("第%d号", round))
		if r.kill(at(updateTime), "update-ref", "refs/heads/main", next) {
			updateKilled++
		}
		require.Empty(t, r.ok("fsck"), "update-ref の強制終了後 (%d回目)", round)
		require.Contains(t, []string{head, next}, r.ok("rev-parse", "main"), "参照は古い値か新しい値のどちらか")

		r.ok("update-ref", "refs/heads/main", next)
		head = next
	}

	t.Logf("強制終了した回数: write-tree %d/%d, update-ref %d/%d", writeKilled, crashRounds, updateKilled, crashRounds)
	assert.NotZero(t, writeKilled, "write-tree を一度も途中で止められていない")
	assert.NotZero(t, updateKilled, "update-ref を一度も途中で止められていない")

	// 最初の2件と計測の1件に、強制終了を挟んだ分が欠けも重複もなく続く
	log := r.ok("log")
	assert.Equal(t, 3+crashRounds, strings.Count(log, "\ncommit ")+1)
	assert.Equal(t, r.git("--git-dir=.pit", "log"), log)
}

func writeArticles(r *repo, edition string) {
	r.t.Helper()
	for i := range crashArticles {
		r.write(fmt.Sprintf("articles/%d.md", i), fmt.Sprintf("%s 記事%d\n", edition, i))
	}
}

// kill はコマンドを始めてから after だけ待って強制終了する。
// 終了が間に合わず、コマンドが最後まで動いたときは false を返す。
func (r *repo) kill(after time.Duration, args ...string) bool {
	r.t.Helper()
	cmd := r.command(args...)
	require.NoError(r.t, cmd.Start())
	time.Sleep(after)
	_ = cmd.Process.Kill() // すでに終わっていればエラーになるが、下で見分ける
	_ = cmd.Wait()
	return !cmd.ProcessState.Exited()
}
