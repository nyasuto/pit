package cmd

import (
	"github.com/nyasuto/pit/internal/repo"
)

// rev-parse command
type RevParseCmd struct {
	Rev string `arg:"" help:"HEAD, ref name, branch name, full hash or short hash"`
}

func (cmd *RevParseCmd) Run() error {
	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	h, err := r.Refs.Resolve(cmd.Rev)
	if err != nil {
		return err
	}
	return printLine(h)
}
