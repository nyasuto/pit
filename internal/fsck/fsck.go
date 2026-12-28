// Package fsck は、保管した内容が壊れていないか、つながりが切れていないかを調べる。
package fsck

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/internal/repo"
	"github.com/nyasuto/pit/pkg/hash"
)

// Problem は見つかった問題1件。
type Problem struct {
	Subject string // オブジェクトのハッシュ、参照の名前、またはファイルのパス
	Reason  string
}

// link は、あるオブジェクトから別のオブジェクトへの参照。
type link struct {
	from hash.SHA1
	to   hash.SHA1
	want objects.ObjectType
	desc string
}

type checker struct {
	repo     *repo.Repo
	types    map[hash.SHA1]objects.ObjectType // 無事だったオブジェクトの種類
	broken   map[hash.SHA1]bool               // あるけれど壊れているオブジェクト
	links    []link
	problems []Problem
}

// Check は r の全オブジェクトと全参照を調べる。
// 問題は Problem として最後まで集め、error は調べられなかったときだけ返す。
func Check(r *repo.Repo) ([]Problem, error) {
	hashes, unknown, err := r.Objects.List()
	if err != nil {
		return nil, err
	}
	names, err := r.Refs.List()
	if err != nil {
		return nil, err
	}

	c := &checker{
		repo:   r,
		types:  make(map[hash.SHA1]objects.ObjectType, len(hashes)),
		broken: make(map[hash.SHA1]bool),
	}
	for _, path := range unknown {
		if rel, err := filepath.Rel(r.Root, path); err == nil {
			path = rel
		}
		c.report(path, "not an object file")
	}
	for _, h := range hashes {
		c.checkObject(h)
	}
	for _, l := range c.links {
		if reason := c.target(l.to, l.want); reason != "" {
			c.report(l.from.String(), fmt.Sprintf("%s: %s", l.desc, reason))
		}
	}
	for _, name := range names {
		c.checkRef(name)
	}
	c.checkHead()
	return c.problems, nil
}

func (c *checker) report(subject, reason string) {
	c.problems = append(c.problems, Problem{Subject: subject, Reason: reason})
}

func (c *checker) checkObject(h hash.SHA1) {
	links, objType, err := inspect(c.repo.Objects, h)
	if err != nil {
		c.broken[h] = true
		c.report(h.String(), err.Error())
		return
	}
	c.types[h] = objType
	c.links = append(c.links, links...)
}

// inspect はオブジェクトの中身を確かめ、そこから指しているものを集める。
func inspect(store *objects.Store, h hash.SHA1) ([]link, objects.ObjectType, error) {
	obj, err := store.ReadVerified(h)
	if err != nil {
		return nil, "", err
	}

	var links []link
	switch obj.Type {
	case objects.ObjectTypeBlob:
	case objects.ObjectTypeTree:
		tree, err := objects.ParseTree(obj.Content())
		if err != nil {
			return nil, "", err
		}
		for _, entry := range tree.Entries {
			if entry.Mode == objects.ModeSubmodule {
				continue // 別のリポジトリのコミットなので、ここにはない
			}
			links = append(links, link{h, entry.Hash, entry.Mode.ObjectType(), fmt.Sprintf("entry %q", entry.Name)})
		}
	case objects.ObjectTypeCommit:
		commit, err := objects.ParseCommit(obj.Content())
		if err != nil {
			return nil, "", err
		}
		links = append(links, link{h, commit.Tree, objects.ObjectTypeTree, "tree"})
		for _, parent := range commit.Parents {
			links = append(links, link{h, parent, objects.ObjectTypeCommit, "parent"})
		}
	case objects.ObjectTypeTag:
		target, targetType, err := objects.ParseTagTarget(obj.Content())
		if err != nil {
			return nil, "", err
		}
		links = append(links, link{h, target, targetType, "object"})
	default:
		return nil, "", fmt.Errorf("unknown object type %q", obj.Type)
	}
	return links, obj.Type, nil
}

// target は、指す先に問題があればその理由を返す。
func (c *checker) target(h hash.SHA1, want objects.ObjectType) string {
	if c.broken[h] {
		return fmt.Sprintf("%s %s is broken", want, h)
	}
	got, ok := c.types[h]
	if !ok {
		return fmt.Sprintf("%s %s is missing", want, h)
	}
	if got != want {
		return fmt.Sprintf("%s is a %s, not a %s", h, got, want)
	}
	return ""
}

func (c *checker) checkRef(name string) {
	h, err := c.repo.Refs.Read(name)
	if err != nil {
		c.report(name, err.Error())
		return
	}
	want := objects.ObjectTypeCommit
	if got, ok := c.types[h]; ok && strings.HasPrefix(name, "refs/tags/") {
		want = got // タグは、注釈付きタグなど、どの種類を指してもよい
	}
	if reason := c.target(h, want); reason != "" {
		c.report(name, reason)
	}
}

// checkHead は HEAD を調べる。まだコミットのないブランチを指すのは正常。
func (c *checker) checkHead() {
	name, err := c.repo.Refs.Head()
	if err != nil {
		c.report("HEAD", err.Error())
		return
	}
	// ブランチを指しているときは、参照の側ですでに調べている
	if name == "HEAD" {
		c.checkRef(name)
	}
}
