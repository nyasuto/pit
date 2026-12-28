package cmd

import (
	"fmt"
	"path/filepath"

	"github.com/nyasuto/pit/internal/repo"
)

// init command
type InitCmd struct {
	Directory string `arg:"" optional:"" help:"Target directory for initialization (default: current directory)"`
}

func (cmd *InitCmd) Run() error {
	targetDir := "."
	if cmd.Directory != "" {
		targetDir = cmd.Directory
	}
	r, err := repo.Init(targetDir)
	if err != nil {
		return fmt.Errorf("failed to initialize repository: %w", err)
	}
	return printLine("Initialized empty Pit repository in " + filepath.Join(r.Root, repo.DirName))
}
