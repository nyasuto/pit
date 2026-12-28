package cmd

import (
	"fmt"
	"strings"

	"github.com/nyasuto/pit/internal/fsck"
)

// fsck command
type FsckCmd struct{}

func (cmd *FsckCmd) Run() error {
	problems, err := fsck.Check()
	if err != nil {
		return fmt.Errorf("failed to check repository: %w", err)
	}
	// 1行に1件を保つため、理由に混ざった改行やタブは空白にする
	clean := strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")
	for _, p := range problems {
		fmt.Printf("%s\t%s\n", clean.Replace(p.Subject), clean.Replace(p.Reason))
	}
	if len(problems) > 0 {
		return fmt.Errorf("fsck found %d problem(s)", len(problems))
	}
	return nil
}
