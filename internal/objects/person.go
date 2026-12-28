package objects

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Person は、コミットの author か committer。だれが、いつ作ったかを表す。
type Person struct {
	Name     string    // 名前
	Email    string    // メールアドレス
	When     time.Time // 日時（TimeZone の時刻で持つ）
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

var timeZone = regexp.MustCompile(`^[+-][0-9]{1,8}$`)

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
	if !timeZone.MatchString(zone) {
		return Person{}, fmt.Errorf("invalid time zone in %q", s)
	}
	p := Person{
		Name:     strings.TrimSuffix(name, " "),
		Email:    email,
		TimeZone: zone,
	}
	// 時差が24時間を超えていても、git と同じく、そのとおりに計算する
	offset := p.zone()/100*60 + p.zone()%100
	p.When = time.Unix(unix, 0).In(time.FixedZone("", offset*60))
	return p, nil
}

// zone は、TimeZone を "時*100+分" の数で返す（"+0900" なら 900）。
func (p Person) zone() int {
	n, _ := strconv.Atoi(p.TimeZone) // 形は parsePerson と NewPerson が確かめている
	return n
}

// Date は、git log と同じ形（Mon Jan 2 15:04:05 2006 +0900）の日時を返す。
func (p Person) Date() string {
	return fmt.Sprintf("%s %+05d", p.When.Format("Mon Jan 2 15:04:05 2006"), p.zone())
}

// ISODate は、git log の %aI と同じ形（2006-01-02T15:04:05+09:00）の日時を返す。
func (p Person) ISODate() string {
	date, zone := p.When.Format("2006-01-02T15:04:05"), p.zone()
	if zone == 0 {
		return date + "Z"
	}
	sign := '+'
	if zone < 0 {
		sign, zone = '-', -zone
	}
	return fmt.Sprintf("%s%c%02d:%02d", date, sign, zone/100, zone%100)
}
