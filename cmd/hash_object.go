package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
)

// hash-object command
type HashObjectCmd struct {
	Write bool   `short:"w" help:"Write the object to the .pit/objects directory"`
	Stdin bool   `help:"Read from stdin instead of a file"`
	File  string `arg:"" optional:"" help:"File to hash"`
}

func (cmd *HashObjectCmd) Validate() error {
	if cmd.Stdin && cmd.File != "" {
		return fmt.Errorf("cannot specify both --stdin and file argument")
	}
	if !cmd.Stdin && cmd.File == "" {
		return fmt.Errorf("requires exactly one file argument when not using --stdin")
	}
	return nil
}

func (cmd *HashObjectCmd) Run() error {
	if err := cmd.Validate(); err != nil {
		return err
	}

	// 保存できない場所なら、標準入力を読み終える前に知らせる
	var store *objects.Store
	if cmd.Write {
		r, err := repo.Find(".")
		if err != nil {
			return err
		}
		store = r.Objects
	}

	data, err := cmd.read()
	if err != nil {
		return err
	}
	blob := objects.NewBlob(data)
	if store != nil {
		if err := store.Write(blob); err != nil {
			return fmt.Errorf("failed to write object: %w", err)
		}
	}
	return printLine(blob.Hash)
}

// read は、標準入力かファイルの中身を返す。
func (cmd *HashObjectCmd) read() ([]byte, error) {
	if cmd.Stdin {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return nil, fmt.Errorf("failed to read from stdin: %w", err)
		}
		return data, nil
	}
	data, err := os.ReadFile(cmd.File)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %q: %w", cmd.File, err)
	}
	return data, nil
}
