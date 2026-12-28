package cmd

import (
	"bufio"
	"errors"
	"io"
	"os"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/pkg/hash"
)

// log command
type LogCmd struct {
	Rev      string `arg:"" optional:"" default:"HEAD" help:"Commit to start from (default: HEAD)"`
	MaxCount int    `short:"n" default:"-1" help:"Number of commits to show (default: all)"`
	Oneline  bool   `help:"Show the short hash and the subject"`
	Format   string `default:"medium" help:"Output format: medium, oneline (full hash), or a line with %H, %h, %an, %ae, %aI, %s, %n, %xNN"`
}

func (cmd *LogCmd) Validate() error {
	if cmd.Oneline && cmd.Format != logFormatMedium && cmd.Format != logFormatOneline {
		return errors.New("cannot specify both --oneline and --format")
	}
	return nil
}

func (cmd *LogCmd) Run() error {
	name := cmd.Format
	if cmd.Oneline {
		name = "%h %s"
	}
	format, err := parseLogFormat(name)
	if err != nil {
		return err
	}

	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	h, err := r.Refs.Resolve(cmd.Rev)
	if err != nil {
		return err
	}

	out := bufio.NewWriter(os.Stdout)
	// 途中で壊れたコミットに当たっても、そこまでの履歴は出力する
	return errors.Join(writeLog(out, r.Objects, h, cmd.MaxCount, format, name == logFormatMedium), out.Flush())
}

// writeLog は h とその祖先を出力する。maxCount が負なら最後までたどる。
// blankBetween なら、コミットの間に空行を入れる。
func writeLog(w io.Writer, store *objects.Store, h hash.SHA1, maxCount int, format formatter, blankBetween bool) error {
	if maxCount == 0 {
		return nil
	}
	n := 0
	return store.WalkHistory(h, func(h hash.SHA1, commit *objects.Commit) (more bool, err error) {
		text := format(h, commit)
		if blankBetween && n > 0 {
			text = "\n" + text
		}
		if _, err := io.WriteString(w, text); err != nil {
			return false, err
		}
		n++
		return n != maxCount, nil
	})
}
