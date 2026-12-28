package cmd

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/nyasuto/pit/internal/objects"
	"github.com/nyasuto/pit/pkg/hash"
)

// --format に書ける、名前の付いた書式。
const (
	logFormatMedium  = "medium"
	logFormatOneline = "oneline"
)

// formatter は、コミット1つ分の出力を返す。
type formatter func(h hash.SHA1, commit *objects.Commit) string

// placeholders は、--format に書ける、コミットごとに変わる項目。意味は git log と同じ。
var placeholders = []struct {
	name  string
	value formatter
}{
	{"H", func(h hash.SHA1, _ *objects.Commit) string { return h.String() }},
	{"h", func(h hash.SHA1, _ *objects.Commit) string { return h.Short(7) }},
	{"an", func(_ hash.SHA1, c *objects.Commit) string { return c.Author.Name }},
	{"ae", func(_ hash.SHA1, c *objects.Commit) string { return c.Author.Email }},
	{"aI", func(_ hash.SHA1, c *objects.Commit) string { return c.Author.ISODate() }},
	{"s", func(_ hash.SHA1, c *objects.Commit) string { return c.Subject() }},
}

// parseLogFormat は --format の値を読み取る。
// 知らない項目は、git のようにそのまま出さずにエラーにする。対応していないことに気づけるように。
func parseLogFormat(format string) (formatter, error) {
	switch {
	case format == logFormatMedium:
		return formatMedium, nil
	case format == logFormatOneline:
		return parseLogFormat("%H %s")
	case !strings.Contains(format, "%"), strings.HasPrefix(format, "format:"), strings.HasPrefix(format, "tformat:"):
		return nil, fmt.Errorf("unknown log format %q", format)
	}

	var parts []formatter
	literal := func(s string) {
		parts = append(parts, func(hash.SHA1, *objects.Commit) string { return s })
	}
	text, rest, found := strings.Cut(format, "%")
	literal(text)
	for found {
		value, after, err := parsePlaceholder(rest)
		if err != nil {
			return nil, err
		}
		parts = append(parts, value)
		text, rest, found = strings.Cut(after, "%")
		literal(text)
	}
	literal("\n")
	return func(h hash.SHA1, commit *objects.Commit) string {
		var b strings.Builder
		for _, part := range parts {
			b.WriteString(part(h, commit))
		}
		return b.String()
	}, nil
}

// parsePlaceholder は、"%" の後ろから項目を1つ読み取り、残りと一緒に返す。
func parsePlaceholder(s string) (value formatter, rest string, err error) {
	constant := func(s string) formatter {
		return func(hash.SHA1, *objects.Commit) string { return s }
	}
	if rest, ok := strings.CutPrefix(s, "%"); ok {
		return constant("%"), rest, nil
	}
	if rest, ok := strings.CutPrefix(s, "n"); ok {
		return constant("\n"), rest, nil
	}
	if code, ok := strings.CutPrefix(s, "x"); ok && len(code) >= 2 {
		if b, err := hex.DecodeString(code[:2]); err == nil {
			return constant(string(b)), code[2:], nil
		}
	}
	for _, p := range placeholders {
		if rest, ok := strings.CutPrefix(s, p.name); ok {
			return p.value, rest, nil
		}
	}
	return nil, "", fmt.Errorf("unknown placeholder in log format: %q", "%"+s)
}

func formatMedium(h hash.SHA1, commit *objects.Commit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "commit %s\n", h)
	if len(commit.Parents) > 1 {
		b.WriteString("Merge:")
		for _, parent := range commit.Parents {
			b.WriteString(" " + parent.Short(7))
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "Author: %s <%s>\n", commit.Author.Name, commit.Author.Email)
	fmt.Fprintf(&b, "Date:   %s\n", commit.Author.Date())
	if lines := commit.MessageLines(); len(lines) > 0 {
		fmt.Fprintf(&b, "\n    %s\n", strings.Join(lines, "\n    "))
	}
	return b.String()
}
