// Package fsck は、保管した内容が壊れていないか、つながりが切れていないかを調べる。
package fsck

import (
	"errors"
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
	packed   bool                             // packfile があり、ないオブジェクトを断定できない
	links    []link
	problems []Problem
}

// Check は r の全オブジェクトと全参照を調べる。
// 問題は Problem として最後まで集め、error は調べられないものがあったときだけ返す。
// packfile があるときは、それ以外を調べた結果と objects.ErrPackUnsupported の両方を返す。
func Check(r *repo.Repo) ([]Problem, error) {
	// ほかのコマンドが保存している最中でも調べられる。一覧を読んだあとに増えたものは、
	// 何かがそれを指していると分かったところで読む（target を参照）。
	hashes, unknown, listErr := r.Objects.List()
	packed := errors.Is(listErr, objects.ErrPackUnsupported)
	if listErr != nil && !packed {
		return nil, listErr
	}
	names, err := r.Refs.List()
	if err != nil {
		return nil, err
	}

	c := &checker{
		repo:   r,
		types:  make(map[hash.SHA1]objects.ObjectType, len(hashes)),
		broken: make(map[hash.SHA1]bool),
		packed: packed,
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
	for _, name := range names {
		c.checkRef(name)
	}
	c.checkHead()
	// links をたどるのは必ず最後にする。target を呼ぶ検査（上の参照の検査など）は、
	// 新しく見つけたオブジェクトの続きを links に足すので、後に回すとその先を見逃す。
	// ここでも増えるので、range は使わない。
	for i := 0; i < len(c.links); i++ {
		l := c.links[i]
		if reason := c.target(l.to, l.want); reason != "" {
			c.report(l.from.String(), fmt.Sprintf("%s: %s", l.desc, reason))
		}
	}
	return c.problems, listErr
}

func (c *checker) report(subject, reason string) {
	c.problems = append(c.problems, Problem{Subject: subject, Reason: reason})
}

func (c *checker) checkObject(h hash.SHA1) {
	links, objType, err := inspect(c.repo.Objects, h)
	if err != nil {
		c.report(h.String(), err.Error())
	}
	if objType == "" {
		c.broken[h] = true
		return
	}
	c.types[h] = objType
	c.links = append(c.links, links...)
}

// inspect はオブジェクトの中身を確かめ、そこから指しているものを集める。
// 読めなければ、種類は空になる。問題はあっても読めるときは、エラーと一緒に種類と links も返す。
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
			if entry.Mode.Canonical() == objects.ModeSubmodule {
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
		return links, obj.Type, commit.ValidateTimeZones()
	case objects.ObjectTypeTag:
		target, targetType, err := objects.ParseTagTarget(obj.Content())
		if err != nil {
			return nil, "", err
		}
		links = append(links, link{h, target, targetType, "object"})
	default:
		// 知らない種類は読み取るところで断るので、種類を足したときにここへ来る
		return nil, "", fmt.Errorf("object type %q cannot be checked", obj.Type)
	}
	return links, obj.Type, nil
}

const branchPrefix = "refs/heads/"

// anyType は、どの種類のオブジェクトを指してもよいことを表す。
const anyType objects.ObjectType = "object"

// target は、指す先に問題があればその理由を返す。
// 指す先が一覧になくても、いまあるなら、そこで読んで links に続きを足す。
func (c *checker) target(h hash.SHA1, want objects.ObjectType) string {
	if _, ok := c.types[h]; !ok && !c.broken[h] && c.repo.Objects.Has(h) {
		c.checkObject(h)
	}
	if c.broken[h] {
		return fmt.Sprintf("%s %s is broken", want, h)
	}
	got, ok := c.types[h]
	if !ok {
		if c.packed {
			return "" // packfile の中にあるかもしれない
		}
		return fmt.Sprintf("%s %s is missing", want, h)
	}
	if want != anyType && got != want {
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
	// git と同じく、コミットに限るのは HEAD とブランチだけ
	want := anyType
	if name == "HEAD" || strings.HasPrefix(name, branchPrefix) {
		want = objects.ObjectTypeCommit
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
	switch {
	case name == "HEAD":
		c.checkRef(name)
	case !strings.HasPrefix(name, branchPrefix):
		c.report("HEAD", fmt.Sprintf("points to %s, not a branch", name))
	default:
		// ブランチは、参照の側ですでに調べている
	}
}
