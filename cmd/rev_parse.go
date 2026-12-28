package cmd

import (
	"fmt"

	"github.com/nyasuto/pit/internal/refs"
)

// rev-parse command
type RevParseCmd struct {
	Rev string `arg:"" help:"HEAD, ref name, branch name, full hash or short hash"`
}

func (cmd *RevParseCmd) Run() error {
	h, err := refs.Resolve(cmd.Rev)
	if err != nil {
		return err
	}
	fmt.Println(h)
	return nil
}
