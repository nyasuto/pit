package cmd

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nyasuto/pit/internal/fsck"
	"github.com/nyasuto/pit/internal/repo"
)

// fsck command
type FsckCmd struct{}

func (cmd *FsckCmd) Run() error {
	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	// 調べられないものがあっても、見つかった問題は出力する
	problems, err := fsck.Check(r)
	if err != nil {
		err = fmt.Errorf("repository is not fully checked: %w", err)
	}
	// 1行に1件を保つため、理由に混ざった改行やタブは空白にする
	clean := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	for _, p := range problems {
		if err := printLine(clean.Replace(p.Subject) + "\t" + clean.Replace(p.Reason)); err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		err = errors.Join(err, fmt.Errorf("fsck found %d problem(s)", len(problems)))
	}
	return err
}
