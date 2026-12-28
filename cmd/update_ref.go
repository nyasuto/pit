package cmd

import (
	"fmt"

	"github.com/nyasuto/pit/internal/repo"
)

// update-ref command
type UpdateRefCmd struct {
	Ref    string `arg:"" help:"Ref to update (refs/heads/main, or HEAD for the current branch)"`
	Commit string `arg:"" help:"Commit the ref should point at"`
}

func (cmd *UpdateRefCmd) Run() error {
	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	h, err := r.Refs.Resolve(cmd.Commit)
	if err != nil {
		return err
	}
	// 読めないコミットを指すと履歴をたどれなくなるので、先に確かめる
	if _, err := r.Objects.ReadCommit(h); err != nil {
		return err
	}
	if err := r.Refs.Update(cmd.Ref, h); err != nil {
		return fmt.Errorf("failed to update ref: %w", err)
	}
	return nil
}
