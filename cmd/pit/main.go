package main

import (
	"fmt"
	"os"

	"github.com/alecthomas/kong"
	"github.com/nyasuto/pit/cmd"
)

type CLI struct {
	Init       cmd.InitCmd       `cmd:"" help:"Initialize a new pit repository"`
	HashObject cmd.HashObjectCmd `cmd:"" help:"Compute hash of a file"`
	CatFile    cmd.CatFileCmd    `cmd:"" help:"Print file from hash"`
	WriteTree  cmd.WriteTreeCmd  `cmd:"" help:"Write tree object from files"`
	CommitTree cmd.CommitTreeCmd `cmd:"" help:"Create a commit object from a tree"`
	UpdateRef  cmd.UpdateRefCmd  `cmd:"" help:"Point a ref at a commit"`
	RevParse   cmd.RevParseCmd   `cmd:"" help:"Print the full hash of a ref or short hash"`
	Log        cmd.LogCmd        `cmd:"" help:"Show commit history"`
	Fsck       cmd.FsckCmd       `cmd:"" help:"Verify that stored objects are intact and connected"`
}

func main() {
	var cli CLI
	parser := kong.Must(&cli,
		kong.Name("pit"),
		kong.Description("A tiny, educational Git implementation in Go"),
		kong.UsageOnError(),
		kong.ConfigureHelp(kong.HelpOptions{
			Compact: true,
		}),
	)

	ctx, err := parser.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", os.Args[0], err)
		os.Exit(1)
	}

	if err := ctx.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", os.Args[0], err)
		os.Exit(1)
	}
}
