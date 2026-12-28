package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/pkg/hash"
)

// commit-tree command
type CommitTreeCmd struct {
	Tree        string   `arg:"" help:"Tree to commit"`
	Parent      []string `short:"p" sep:"none" help:"Parent commit (omit for the first commit)"`
	Message     []string `short:"m" sep:"none" required:"" help:"Commit message (repeat for more paragraphs)"`
	AuthorName  string   `env:"PIT_AUTHOR_NAME" help:"Author name (default: login name)"`
	AuthorEmail string   `env:"PIT_AUTHOR_EMAIL" help:"Author email (default: login name@host name)"`
}

func (cmd *CommitTreeCmd) Validate() error {
	if len(cmd.Parent) > 1 {
		return errors.New("only one parent is supported")
	}
	return nil
}

func (cmd *CommitTreeCmd) Run() error {
	r, err := repo.Find(".")
	if err != nil {
		return err
	}
	tree, err := r.Refs.Resolve(cmd.Tree)
	if err != nil {
		return err
	}
	treeObj, err := r.Objects.ReadVerified(tree)
	if err != nil {
		return err
	}
	if treeObj.Type != objects.ObjectTypeTree {
		return fmt.Errorf("object %s is a %s, not a tree", tree, treeObj.Type)
	}

	// 空の -p は、親の取得に失敗した印なので、最初のコミットとは扱わない
	var parent *hash.SHA1
	if len(cmd.Parent) == 1 {
		h, err := r.Refs.Resolve(cmd.Parent[0])
		if err != nil {
			return fmt.Errorf("parent: %w", err)
		}
		if _, err := r.Objects.ReadCommit(h); err != nil {
			return fmt.Errorf("parent: %w", err)
		}
		parent = &h
	}

	name, email, err := cmd.author()
	if err != nil {
		return err
	}
	commit := objects.NewCommitWithParent(tree, parent, joinMessages(cmd.Message))
	commit.SetAuthor(name, email)
	if err := commit.Validate(); err != nil {
		return err
	}

	obj := commit.ToObject()
	if err := r.Objects.Write(obj); err != nil {
		return fmt.Errorf("failed to write commit: %w", err)
	}
	return printLine(obj.Hash)
}

// joinMessages は、複数の -m を git と同じく空行で区切った段落にする。
func joinMessages(messages []string) string {
	var b strings.Builder
	for _, message := range messages {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(message)
		if message != "" && !strings.HasSuffix(message, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// author は、指定のない項目をログイン名とホスト名で補う。
func (cmd *CommitTreeCmd) author() (name, email string, err error) {
	name, email = cmd.AuthorName, cmd.AuthorEmail
	if name != "" && email != "" {
		return name, email, nil
	}
	u, err := user.Current()
	if err != nil {
		return "", "", fmt.Errorf("author is unknown, set PIT_AUTHOR_NAME and PIT_AUTHOR_EMAIL: %w", err)
	}
	if name == "" {
		name = u.Username
	}
	if email == "" {
		host, err := os.Hostname()
		if err != nil {
			return "", "", fmt.Errorf("author email is unknown, set PIT_AUTHOR_EMAIL: %w", err)
		}
		email = u.Username + "@" + host
	}
	return name, email, nil
}
