package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/pkg/hash"
)

const (
	logFormatMedium  = "medium"
	logFormatOneline = "oneline"
	logFormatTSV     = "tsv"
)

// log command
type LogCmd struct {
	Rev      string `arg:"" optional:"" default:"HEAD" help:"Commit to start from (default: HEAD)"`
	MaxCount int    `short:"n" default:"-1" help:"Number of commits to show (default: all)"`
	Oneline  bool   `help:"Shorthand for --format=oneline"`
	Format   string `enum:"medium,oneline,tsv" default:"medium" help:"Output format: medium, oneline, or tsv (hash, RFC 3339 date, subject)"`
}

func (cmd *LogCmd) Validate() error {
	if cmd.Oneline && cmd.Format != logFormatMedium && cmd.Format != logFormatOneline {
		return errors.New("cannot specify both --oneline and --format")
	}
	return nil
}

func (cmd *LogCmd) Run() error {
	format := cmd.Format
	if cmd.Oneline {
		format = logFormatOneline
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
	return errors.Join(writeLog(out, r.Objects, h, cmd.MaxCount, format), out.Flush())
}

// writeLog は h とその祖先を出力する。maxCount が負なら最後までたどる。
func writeLog(w io.Writer, store *objects.Store, h hash.SHA1, maxCount int, format string) error {
	if maxCount == 0 {
		return nil
	}
	n := 0
	return store.WalkHistory(h, func(h hash.SHA1, commit *objects.Commit) (more bool, err error) {
		text := formatCommit(h, commit, format)
		if format == logFormatMedium && n > 0 {
			text = "\n" + text
		}
		if _, err := io.WriteString(w, text); err != nil {
			return false, err
		}
		n++
		return n != maxCount, nil
	})
}

func formatCommit(h hash.SHA1, commit *objects.Commit, format string) string {
	switch format {
	case logFormatOneline:
		return fmt.Sprintf("%s %s\n", h.Short(7), commit.Subject())
	case logFormatTSV:
		// 列がずれないように、題名のタブと復帰文字は空白にする
		subject := strings.NewReplacer("\t", " ", "\r", " ").Replace(commit.Subject())
		return fmt.Sprintf("%s\t%s\t%s\n", h, commit.Author.When.Format(time.RFC3339), subject)
	default:
		return formatMedium(h, commit)
	}
}

func formatMedium(h hash.SHA1, commit *objects.Commit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "commit %s\n", h)
	if len(commit.Parents) > 1 {
		b.WriteString("Merge:")
		for _, parent := range commit.Parents {
			b.WriteString(" " + parent.Short(7))
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Author: %s <%s>\n", commit.Author.Name, commit.Author.Email)
	fmt.Fprintf(&b, "Date:   %s\n", commit.Author.When.Format("Mon Jan 2 15:04:05 2006 -0700"))
	if message := strings.TrimRight(commit.Message, "\n"); message != "" {
		fmt.Fprintf(&b, "\n    %s\n", strings.ReplaceAll(message, "\n", "\n    "))
	}
	return b.String()
}
