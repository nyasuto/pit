package objects

import (
	"fmt"
	"strings"
)

var escapes = map[byte]string{
	'\a': `\a`, '\b': `\b`, '\t': `\t`, '\n': `\n`, '\v': `\v`, '\f': `\f`, '\r': `\r`,
	'"': `\"`, '\\': `\\`,
}

// quotePath は、改行などを含む名前を、git と同じ引用符付きの形にする。
// 日本語など ASCII でない文字も、git の既定と同じく8進数にする。
func quotePath(name string) string {
	var b strings.Builder
	quoted := false
	for _, c := range []byte(name) {
		escape, ok := escapes[c]
		switch {
		case ok:
			b.WriteString(escape)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, `\%03o`, c)
		default:
			b.WriteByte(c)
			continue
		}
		quoted = true
	}
	if !quoted {
		return name
	}
	return `"` + b.String() + `"`
}
