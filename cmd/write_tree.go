package cmd

import (
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/internal/worktree"
)

// write-tree command
type WriteTreeCmd struct{}

func (cmd *WriteTreeCmd) Run() error {
	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	// どこで実行しても、git と同じくリポジトリ全体を対象にする
	tree, err := worktree.WriteTree(r.Objects, r.Root)
	if err != nil {
		return err
	}
	return printLine(tree)
}
