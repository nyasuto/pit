package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_Log_Date_MatchesGit(t *testing.T) {
	r := newRepo(t)
	tree := r.ok("write-tree")
	// 1797764400 は冬、1782000000 は夏
	for _, date := range []string{
		"1797764400 +0900", "1782000000 +0100", "1797764400 +0100", "1797764400 -0330", "1797764400 +0000", "1797764400 -0000", "1782000000 +0000",
		"1797764400 +2500", "1797764400 -9959", "1797764400 +0090", "1797764400 +051800", "1797764400 +00000900", "1797764400 +12345678", "1797764400 -7", "0 +0000",
	} {
		h := r.object("commit", fmt.Sprintf("tree %s\nauthor A <a@example.com> %s\ncommitter A <a@example.com> 1 +0000\n\nm\n", tree, date))
		// 夏時間のある地域で動かしても、コミットに書かれた時差で表示する
		// （Troll は冬が +0000、夏が +0200）
		for _, tz := range []string{"UTC", "Asia/Tokyo", "Antarctica/Troll"} {
			r.env = []string{"TZ=" + tz}
			assert.Equal(t, r.git("--git-dir=.pit", "log", h), r.ok("log", h), "%s TZ=%s", date, tz)
			// git 2.45 より前は、時差がないときに Z ではなく +00:00 と書く
			iso := strings.Replace(r.git("--git-dir=.pit", "log", "--format=%aI", h), "+00:00", "Z", 1)
			assert.Equal(t, iso, r.ok("log", "--format=%aI", h), "%s TZ=%s", date, tz)
		}
	}
}

func Test_Log_Message_MatchesGit(t *testing.T) {
	r := newRepo(t)
	tree := r.ok("write-tree")
	for _, message := range []string{
		"題名\n\n本文\n", "\u3000全角の空白で始まる\u3000\n", "  半角の空白で始まる  \n  2行目\t\n\n本文  \n\n\n続き\n\n",
		" \n\t\n題名\n \n本文\n", "\r\n題名\r\n\r\n本文\r\n", "\u00a0改行しない空白\u00a0\n", "\v\f縦タブ\v\f\n", "改行なし", "\n\n", "", "NUL\x00の後ろ\n\n本文\n",
	} {
		h := r.object("commit", "tree "+tree+"\nauthor A <a@example.com> 1 +0000\ncommitter A <a@example.com> 1 +0000\n\n"+message)
		for _, args := range [][]string{{"log"}, {"log", "--format=oneline"}, {"log", "--format=%s"}} {
			args = append(args, h)
			assert.Equal(t, r.git(append([]string{"--git-dir=.pit"}, args...)...), r.ok(args...), "%q %v", message, args)
		}
	}
}

func Test_Log_AuthorName_MatchesGit(t *testing.T) {
	r := newRepo(t)
	tree := r.ok("write-tree")
	for _, name := range []string{"A  B", "  A", "A  ", "A \t", ""} {
		h := r.object("commit", "tree "+tree+"\nauthor "+name+" <a@example.com> 1 +0000\ncommitter A <a@example.com> 1 +0000\n\nm\n")
		assert.Equal(t, r.git("--git-dir=.pit", "log", h), r.ok("log", h), "%q", name)
		assert.Equal(t, r.git("--git-dir=.pit", "log", "--format=[%an]", h), r.ok("log", "--format=[%an]", h), "%q", name)
	}
}

func Test_Log_Format_MatchesGit(t *testing.T) {
	r, _, commits := mergeRepo(t)
	for _, format := range []string{
		"oneline", "medium", "%H%x09%aI%x09%s", "%h %an <%ae>", "100%% %s%n--%x2d", "%H", "%x41%x00%xfF",
	} {
		assert.Equal(t, r.git("--git-dir=.pit", "log", "--abbrev=7", "--format="+format), r.ok("log", "--format="+format), format)
	}
	// ％の後ろを黙ってそのまま出すと、対応していないことに気づけない
	for _, format := range []string{"%", "%s %", "%z", "%a", "%x0", "%xzz", "short", "", "format:%H", "tformat:%H", "tsv"} {
		res := r.run("log", "--format="+format, commits["base"])
		assert.NotEqual(t, 0, res.code, format)
		assert.Empty(t, res.stdout, format)
		assert.Contains(t, res.stderr, "log format", "途中で落ちたのではなく、書式の間違いだと伝える: %s", format)
	}
	assert.Equal(t, strings.Count(r.ok("log", "--oneline"), "\n"), strings.Count(r.ok("log", "--oneline", "--format=oneline"), "\n"))
	r.fails("log", "--oneline", "--format=%H")
}
