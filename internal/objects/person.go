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
	When     time.Time // 日時。Location は使わず、表示するときに TimeZone の時刻にする
	TimeZone string    // 時差（例: "+0900"）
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
	return p.validateTimeZone()
}

// validateTimeZone は、時差が git fsck の認める形かを調べる。
func (p Person) validateTimeZone() error {
	if len(p.TimeZone) != len("+0900") || !timeZone.MatchString(p.TimeZone) {
		return fmt.Errorf("time zone %q is not a sign and 4 digits", p.TimeZone)
	}
	return nil
}

// timeZone は、読み取れる時差の形。git fsck が認めるのは4桁だけだが、git log は
// 古い履歴にあるほかの桁数も読む。8桁までなら、32ビットの int にも収まる。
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
	return Person{
		Name:     strings.TrimSuffix(name, " "),
		Email:    email,
		When:     time.Unix(unix, 0),
		TimeZone: zone,
	}, nil
}

// zone は、TimeZone を "時*100+分" の数で返す（"+0900" なら 900）。
func (p Person) zone() int {
	n, _ := strconv.Atoi(p.TimeZone) // 形は、読むときは parsePerson、作るときは validate が確かめている
	return n
}

// format は、When を TimeZone の時刻にして、layout の形で返す。
func (p Person) format(layout string) string {
	zone := p.zone()
	// 時差が24時間を超えていても、git と同じく、そのとおりに計算する
	minutes := zone/100*60 + zone%100
	return p.When.UTC().Add(time.Duration(minutes) * time.Minute).Format(layout)
}

// DisplayName は、git log と同じく、後ろの空白を除いた名前を返す。
// 読み取るときに除くと、書き戻したときに元と違う内容になる。
func (p Person) DisplayName() string {
	return strings.TrimRight(p.Name, " \t\r")
}

// Date は、git log と同じ形（Mon Jan 2 15:04:05 2006 +0900）の日時を返す。
func (p Person) Date() string {
	return fmt.Sprintf("%s %+05d", p.format("Mon Jan 2 15:04:05 2006"), p.zone())
}

// ISODate は、git log の %aI と同じ形（2006-01-02T15:04:05+09:00）の日時を返す。
func (p Person) ISODate() string {
	date, zone := p.format("2006-01-02T15:04:05"), p.zone()
	if zone == 0 {
		return date + "Z"
	}
	sign := '+'
	if zone < 0 {
		sign, zone = '-', -zone
	}
	return fmt.Sprintf("%s%c%02d:%02d", date, sign, zone/100, zone%100)
}
