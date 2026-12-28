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

type Person struct {
	Name     string    // 名前
	Email    string    // メールアドレス
	When     time.Time // 日時
	TimeZone string    // タイムゾーン（例: "+0900"）
}

// NewPerson は、日時を今にした Person を返す。
func NewPerson(name, email string) Person {
	now := time.Now()
	return Person{
		Name:     name,
		Email:    email,
		When:     now,
		TimeZone: now.Format("-0700"), // Git形式のタイムゾーン (+0900, -0800等)
	}
}

func (p Person) String() string {
	return fmt.Sprintf("%s <%s> %d %s", p.Name, p.Email, p.When.Unix(), p.TimeZone)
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

func (p Person) validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("name is empty")
	}
	if strings.TrimSpace(p.Email) == "" {
		return errors.New("email is empty")
	}
	// 改行や山括弧があると、author行の区切りが分からなくなる
	if strings.ContainsAny(p.Name+p.Email, "<>\n\x00") {
		return errors.New("must not contain '<', '>', newline or NUL")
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
