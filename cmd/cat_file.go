package cmd

import (
	"fmt"
	"os"

	"github.com/nyasuto/pit/internal/repo"
)

// cat-file command
type CatFileCmd struct {
	Print bool   `short:"p" help:"Print the object from the .pit/objects directory"`
	Type  bool   `short:"t" help:"Print the type from the .pit/objects directory"`
	Hash  string `arg:"" name:"object" help:"HEAD, ref name, branch name, full hash or short hash"`
}

func (cmd *CatFileCmd) Validate() error {
	if cmd.Hash == "" {
		return fmt.Errorf("hash must be specified")
	}
	if cmd.Print && cmd.Type {
		return fmt.Errorf("cannot specify both -p and -t")
	}
	return nil
}

func (cmd *CatFileCmd) Run() error {
	if err := cmd.Validate(); err != nil {
		return err
	}

	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	h, err := r.Refs.Resolve(cmd.Hash)
	if err != nil {
		return err
	}
	obj, err := r.Objects.ReadUnverified(h)
	if err != nil {
		return fmt.Errorf("failed to read object %q: %w", cmd.Hash, err)
	}

	// デフォルト動作: オプション未指定時は -p 動作
	if !cmd.Print && !cmd.Type {
		cmd.Print = true
	}

	if cmd.Print {
		content, err := obj.Format()
		if err != nil {
			return fmt.Errorf("failed to print object %q: %w", cmd.Hash, err)
		}
		_, err = os.Stdout.Write(content)
		return err
	}
	if cmd.Type {
		return printLine(obj.Type)
	}
	return fmt.Errorf("no action specified, use -p to print or -t to print type")
}
