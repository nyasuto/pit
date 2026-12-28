package cmd

import (
	"fmt"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/refs"
)

// update-ref command
type UpdateRefCmd struct {
	Ref    string `arg:"" help:"Ref to update (refs/heads/main, or HEAD for the current branch)"`
	Commit string `arg:"" help:"Commit the ref should point at"`
}

func (cmd *UpdateRefCmd) Run() error {
	h, err := refs.Resolve(cmd.Commit)
	if err != nil {
		return err
	}
	// 読めないコミットを指すと履歴をたどれなくなるので、先に確かめる
	if _, err := objects.ReadCommit(h); err != nil {
		return err
	}
	if err := refs.Update(cmd.Ref, h); err != nil {
		return fmt.Errorf("failed to update ref: %w", err)
	}
	return nil
}
