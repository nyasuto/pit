package objects

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nyasuto/pit/pkg/hash"
)

type Commit struct {
	Tree    hash.SHA1  // ルートTreeオブジェクトのハッシュ
	Parents *hash.SHA1 // 親コミットのハッシュ（最初のコミットではnil）
	Author  Person     // 作成者情報
	Message string     // コミットメッセージ
}

type Person struct {
	Name     string    // 名前
	Email    string    // メールアドレス
	When     time.Time // 日時
	TimeZone string    // タイムゾーン（例: "+0900"）
}

func (c *Commit) SetAuthor(name, email string) {
	c.Author = newPerson(name, email)
}

func newPerson(name, email string) Person {
	now := time.Now()
	return Person{
		Name:     name,
		Email:    email,
		When:     now,
		TimeZone: now.Format("-0700"), // Git形式のタイムゾーン (+0900, -0800等)
	}
}

func NewCommit(tree hash.SHA1, message string) *Commit {
	return NewCommitWithParent(tree, nil, message)
}

func NewCommitWithAuthor(tree hash.SHA1, message, authorName, authorEmail string) *Commit {
	commit := NewCommit(tree, message)
	commit.SetAuthor(authorName, authorEmail)
	return commit
}

func NewCommitWithParent(tree hash.SHA1, parents *hash.SHA1, message string) *Commit {
	return &Commit{
		Tree:    tree,
		Parents: parents,
		Message: message,
	}
}
func (c *Commit) Serialize() []byte {
	var data []byte

	// tree行
	data = append(data, []byte("tree "+c.Tree.String()+"\n")...)

	// parent行（存在する場合のみ）
	if c.Parents != nil {
		data = append(data, []byte("parent "+c.Parents.String()+"\n")...)
	}

	// author行とcommitter行（Author情報が設定されている場合）
	if c.Author.Name != "" {
		timestamp := c.Author.When.Unix()
		authorLine := fmt.Sprintf("author %s <%s> %d %s\n",
			c.Author.Name, c.Author.Email, timestamp, c.Author.TimeZone)
		committerLine := fmt.Sprintf("committer %s <%s> %d %s\n",
			c.Author.Name, c.Author.Email, timestamp, c.Author.TimeZone)

		data = append(data, []byte(authorLine)...)
		data = append(data, []byte(committerLine)...)
	}

	// 空行 + メッセージ（末尾の改行は1つだけ補う）
	data = append(data, []byte("\n"+c.Message)...)
	if !strings.HasSuffix(c.Message, "\n") {
		data = append(data, '\n')
	}
	return data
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
	if strings.TrimSpace(c.Author.Name) == "" {
		return errors.New("author name is empty")
	}
	if strings.TrimSpace(c.Author.Email) == "" {
		return errors.New("author email is empty")
	}
	// 改行や山括弧があると、author行の区切りが分からなくなる
	if strings.ContainsAny(c.Author.Name+c.Author.Email, "<>\n\x00") {
		return errors.New("author must not contain '<', '>', newline or NUL")
	}
	if strings.TrimSpace(c.Message) == "" {
		return errors.New("commit message is empty")
	}
	if strings.ContainsRune(c.Message, 0) {
		return errors.New("commit message must not contain NUL")
	}
	return nil
}

// Subject はメッセージの最初の段落を1行にして返す。
func (c *Commit) Subject() string {
	var lines []string
	for _, line := range strings.Split(c.Message, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(lines) > 0 {
				break
			}
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, " ")
}

// ParseCommit は Serialize の逆で、ヘッダーを除いたcommitの中身を読み取る。
// 親が2つ以上のマージコミットには対応していない。
func ParseCommit(content []byte) (*Commit, error) {
	head, message, found := bytes.Cut(content, []byte("\n\n"))
	if !found {
		return nil, errors.New("invalid commit: no blank line before message")
	}

	commit := &Commit{Message: string(message)}
	var hasTree, hasAuthor bool
	for _, line := range strings.Split(string(head), "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "tree":
			tree, err := hash.Parse(value)
			if err != nil {
				return nil, fmt.Errorf("invalid commit: tree: %w", err)
			}
			commit.Tree, hasTree = tree, true
		case "parent":
			if commit.Parents != nil {
				return nil, errors.New("merge commits are not supported")
			}
			parent, err := hash.Parse(value)
			if err != nil {
				return nil, fmt.Errorf("invalid commit: parent: %w", err)
			}
			commit.Parents = &parent
		case "author":
			author, err := parsePerson(value)
			if err != nil {
				return nil, fmt.Errorf("invalid commit: author: %w", err)
			}
			commit.Author, hasAuthor = author, true
		}
	}
	if !hasTree {
		return nil, errors.New("invalid commit: no tree")
	}
	if !hasAuthor {
		return nil, errors.New("invalid commit: no author")
	}
	return commit, nil
}

// parsePerson は "名前 <メール> 秒 +0900" を読み取る。
func parsePerson(s string) (Person, error) {
	name, rest, ok := strings.Cut(s, "<")
	if !ok {
		return Person{}, fmt.Errorf("no email in %q", s)
	}
	email, when, ok := strings.Cut(rest, "> ")
	if !ok {
		return Person{}, fmt.Errorf("no date in %q", s)
	}
	seconds, zone, ok := strings.Cut(when, " ")
	if !ok {
		return Person{}, fmt.Errorf("no time zone in %q", s)
	}
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return Person{}, fmt.Errorf("invalid date in %q", s)
	}
	offset, err := time.Parse("-0700", zone)
	if err != nil {
		return Person{}, fmt.Errorf("invalid time zone in %q", s)
	}
	return Person{
		Name:     strings.TrimSuffix(name, " "),
		Email:    email,
		When:     time.Unix(unix, 0).In(offset.Location()),
		TimeZone: zone,
	}, nil
}

// ReadCommit は h のcommitを読み取る。内容がハッシュと合わなければエラーにする。
func ReadCommit(h hash.SHA1) (*Commit, error) {
	obj, err := ReadVerified(h)
	if err != nil {
		return nil, err
	}
	if obj.Type != ObjectTypeCommit {
		return nil, fmt.Errorf("object %s is a %s, not a commit", h, obj.Type)
	}
	commit, err := ParseCommit(obj.Content())
	if err != nil {
		return nil, fmt.Errorf("object %s: %w", h, err)
	}
	return commit, nil
}
