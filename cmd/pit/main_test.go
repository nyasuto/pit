package main

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nyasuto/pit/pkg/hash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// テスト用の実行ファイル自身を pit として起動し直し、終了コードまで確かめる。
const runAsPitEnv = "PIT_TEST_RUN_AS_PIT"

func TestMain(m *testing.M) {
	if os.Getenv(runAsPitEnv) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

type result struct {
	stdout string
	stderr string
	code   int
}

type repo struct {
	t   *testing.T
	dir string
	env []string
}

// newRepo は空のディレクトリで pit init を済ませる。
func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.ok("init")
	return r
}

// environ は、GIT_ で始まるものを除いた環境変数を返す。
// git のフックからテストを動かすと GIT_DIR などが渡され、
// 残しておくと、テストの git が開発者の本物のリポジトリを書き換える。
func environ() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_")
	})
}

func (r *repo) command(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = r.dir
	// シェルと同じく PWD も渡す。シンボリックリンク越しの場所は、これがないと伝わらない
	cmd.Env = append(environ(), runAsPitEnv+"=1", "PWD="+r.dir)
	cmd.Env = append(cmd.Env, r.env...)
	return cmd
}

func (r *repo) run(args ...string) result {
	r.t.Helper()
	return r.runCommand(r.command(args...))
}

// shell は、setup のシェルコマンドで umask や容量の制限をかけてから pit を動かす。
func (r *repo) shell(setup string, args ...string) *exec.Cmd {
	pit := r.command()
	cmd := exec.Command("sh", append([]string{"-c", setup + `; exec "$0" "$@"`, pit.Path}, args...)...)
	cmd.Dir, cmd.Env = pit.Dir, pit.Env
	return cmd
}

// runCommand は cmd を実行する。cmd に Stdout があれば、そのまま使う。
func (r *repo) runCommand(cmd *exec.Cmd) result {
	r.t.Helper()
	var stdout, stderr bytes.Buffer
	if cmd.Stdout == nil {
		cmd.Stdout = &stdout
	}
	cmd.Stderr = &stderr
	err := cmd.Run()
	if _, isExit := err.(*exec.ExitError); err != nil && !isExit {
		r.t.Fatalf("%v: %v", cmd.Args, err)
	}
	return result{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

// ok は成功するはずのコマンドを実行し、末尾の改行を除いた標準出力を返す。
func (r *repo) ok(args ...string) string {
	r.t.Helper()
	res := r.run(args...)
	require.Equal(r.t, 0, res.code, "pit %v: %s", args, res.stderr)
	return strings.TrimSuffix(res.stdout, "\n")
}

// fails は失敗するはずのコマンドを実行し、標準エラー出力を返す。
func (r *repo) fails(args ...string) string {
	r.t.Helper()
	res := r.run(args...)
	require.NotEqual(r.t, 0, res.code, "pit %v は失敗するはず: %s", args, res.stdout)
	assert.NotEmpty(r.t, res.stderr)
	return res.stderr
}

// outsideRepository は、リポジトリの外にある空のディレクトリを使う repo を返す。
func outsideRepository(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	// pit はシンボリックリンクをたどった先の親を探すので、同じ場所を調べる
	real, err := filepath.EvalSymlinks(r.dir)
	require.NoError(t, err)
	for dir := real; dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".pit")); err == nil {
			t.Fatalf("%s に .pit があるので、リポジトリの外の動作を試せない。TMPDIR を変えてください", dir)
		}
	}
	return r
}

// in は、同じリポジトリのサブディレクトリで pit を動かすための repo を返す。
func (r *repo) in(dir string) *repo {
	r.t.Helper()
	sub := *r
	sub.dir = filepath.Join(r.dir, dir)
	require.NoError(r.t, os.MkdirAll(sub.dir, 0o755))
	return &sub
}

func (r *repo) write(name, content string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(r.t, os.WriteFile(path, []byte(content), 0o644))
}

// git は本家の git を、個人の設定を読ませずに実行する。
func (r *repo) git(args ...string) string {
	r.t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		if os.Getenv("CI") != "" {
			r.t.Fatal("CI では git との照合を飛ばさない")
		}
		r.t.Skip("git がないので照合を飛ばす")
	}
	// GIT_CONFIG_GLOBAL だけでは、既定の場所にある個人の ignore は止まらない
	cmd := exec.Command("git", append([]string{"-c", "core.excludesFile=/dev/null"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(environ(), r.env...)
	cmd.Env = append(cmd.Env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, "git %v: %s", args, out)
	return strings.TrimSuffix(string(out), "\n")
}

// object は、pit や git では作れない形のものも含めて、オブジェクトをそのまま保存する。
// git hash-object --literally は、新しい git では知らない種類を作れないので使わない。
func (r *repo) object(objType, content string) string {
	r.t.Helper()
	data := fmt.Appendf(nil, "%s %d\x00%s", objType, len(content), content)
	h := hash.Hash(data).String()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	_, err := zw.Write(data)
	require.NoError(r.t, err)
	require.NoError(r.t, zw.Close())
	require.NoError(r.t, os.MkdirAll(filepath.Dir(r.objectPath(h)), 0o755))
	require.NoError(r.t, os.WriteFile(r.objectPath(h), buf.Bytes(), 0o444))
	return h
}

func (r *repo) objectPath(hash string) string {
	return filepath.Join(r.dir, ".pit", "objects", hash[:2], hash[2:])
}
