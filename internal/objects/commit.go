package objects

import (
	"bytes"
	"errors"
	"fmt"
	"iter"
	"strings"

	"github.com/nyasuto/pit/pkg/hash"
)

// Commit は1つのコミット。
//
// git が普通に作る形なら、ParseCommit で読んで Serialize で書くと、元と同じ内容に戻る。
// author の空白が足りない、日時が0で始まる、といった崩れた形は読めるが、書くと整った形になり
// ハッシュが変わる。別のリポジトリへ写すだけなら、読み取ったオブジェクトをそのまま使うこと。
type Commit struct {
	Tree      hash.SHA1   // ルートTreeオブジェクトのハッシュ
	Parents   []hash.SHA1 // 親コミットのハッシュ（最初のコミットでは空、マージでは2つ以上）
	Author    Person      // 変更を作った人
	Committer Person      // コミットを作った人
	// Extra は committer より後のヘッダー（encoding や gpgsig など）を、行ごとそのまま持つ。
	// 内容を変えて書き直すと gpgsig は合わなくなるので、使う側で除くこと。
	Extra   string
	Message string // コミットメッセージ
}

// NewCommit は、author が自分で作ったコミットを返す。
// git と同じく、message が改行で終わっていなければ補う。
func NewCommit(tree hash.SHA1, parents []hash.SHA1, author Person, message string) *Commit {
	if !strings.HasSuffix(message, "\n") {
		message += "\n"
	}
	return &Commit{
		Tree:      tree,
		Parents:   parents,
		Author:    author,
		Committer: author,
		Message:   message,
	}
}

// Serialize は、オブジェクトのヘッダーを除いたcommitの中身を返す。
func (c *Commit) Serialize() []byte {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "tree %s\n", c.Tree)
	for _, parent := range c.Parents {
		fmt.Fprintf(&buf, "parent %s\n", parent)
	}
	fmt.Fprintf(&buf, "author %s\n", c.Author)
	fmt.Fprintf(&buf, "committer %s\n", c.Committer)
	buf.WriteString(c.Extra)
	buf.WriteString("\n")
	buf.WriteString(c.Message)
	return buf.Bytes()
}

func (c *Commit) ToObject() object {
	data := c.Serialize()
	return New(ObjectTypeCommit, data)
}

// Validate は、Gitが壊れていると見なす形のコミットを保存前に見つける。
func (c *Commit) Validate() error {
	if c.Tree.IsZero() {
		return errors.New("commit has no tree")
	}
	if err := c.Author.validate(); err != nil {
		return fmt.Errorf("author %w", err)
	}
	if err := c.Committer.validate(); err != nil {
		return fmt.Errorf("committer %w", err)
	}
	if strings.TrimSpace(c.Message) == "" {
		return errors.New("commit message is empty")
	}
	if strings.ContainsRune(c.Message, 0) {
		return errors.New("commit message must not contain NUL")
	}
	return nil
}

// ValidateTimeZones は、author と committer の時差が git fsck の認める形かを調べる。
// ほかの桁数の時差も log では表示するので、ParseCommit ではエラーにしない。
func (c *Commit) ValidateTimeZones() error {
	if err := c.Author.validateTimeZone(); err != nil {
		return fmt.Errorf("author %w", err)
	}
	if err := c.Committer.validateTimeZone(); err != nil {
		return fmt.Errorf("committer %w", err)
	}
	return nil
}

// Subject は、メッセージの最初の段落を1行にして返す。git log の %s と同じ。
func (c *Commit) Subject() string {
	var b strings.Builder
	for line := range c.MessageLines() {
		if line == "" {
			break
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(line)
	}
	return b.String()
}

// MessageLines は、git log と同じ形に整えたメッセージを、1行ずつ渡す。
// 各行の終わりの空白と、前後の空行を除き、NUL があればそこで終わる。全角の空白は除かない。
// encoding ヘッダーがあっても、git と違って UTF-8 には変換しない。
// 改行だけの巨大なメッセージでもメモリを使わないように、スライスにはしない。
func (c *Commit) MessageLines() iter.Seq[string] {
	return func(yield func(string) bool) {
		message, _, _ := strings.Cut(c.Message, "\x00")
		started := false
		blanks := 0 // まだ渡していない空行。後ろに行が続くときだけ渡す
		for line := range strings.SplitSeq(message, "\n") {
			line = strings.TrimRight(line, " \t\r")
			if line == "" {
				blanks++
				continue
			}
			for ; blanks > 0; blanks-- {
				if started && !yield("") {
					return
				}
			}
			started = true
			if !yield(line) {
				return
			}
		}
	}
}

// cutHeader は、コミットや注釈付きタグの中身を、ヘッダーの行とメッセージに分ける。
func cutHeader(content string) (head, message string, err error) {
	head, message, found := strings.Cut(content, "\n\n")
	if found {
		return head, message, nil
	}
	// git は、空行もメッセージもないものも正常として扱う
	if head, found = strings.CutSuffix(content, "\n"); found {
		return head, "", nil
	}
	return "", "", errors.New("header is cut off")
}

// ParseCommit は Serialize の逆で、ヘッダーを除いたcommitの中身を読み取る。
func ParseCommit(content []byte) (*Commit, error) {
	head, message, err := cutHeader(string(content))
	if err != nil {
		return nil, fmt.Errorf("invalid commit: %w", err)
	}

	// ヘッダーは tree、parent（0個以上）、author、committer、その他の順に並ぶ
	rest := head + "\n"
	next := func(key string) (value string, ok bool) {
		line, after, _ := strings.Cut(rest, "\n")
		if value, ok = strings.CutPrefix(line, key+" "); ok {
			rest = after
		}
		return value, ok
	}

	commit := &Commit{Message: message}
	value, ok := next("tree")
	if !ok {
		return nil, errors.New("invalid commit: no tree")
	}
	if commit.Tree, err = hash.Parse(value); err != nil {
		return nil, fmt.Errorf("invalid commit: tree: %w", err)
	}
	for {
		value, ok := next("parent")
		if !ok {
			break
		}
		parent, err := hash.Parse(value)
		if err != nil {
			return nil, fmt.Errorf("invalid commit: parent: %w", err)
		}
		commit.Parents = append(commit.Parents, parent)
	}
	for _, field := range []struct {
		key    string
		person *Person
	}{{"author", &commit.Author}, {"committer", &commit.Committer}} {
		value, ok := next(field.key)
		if !ok {
			return nil, fmt.Errorf("invalid commit: no %s", field.key)
		}
		if *field.person, err = parsePerson(value); err != nil {
			return nil, fmt.Errorf("invalid commit: %s: %w", field.key, err)
		}
	}
	commit.Extra = rest
	return commit, nil
}
