package objects

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nyasuto/pit/pkg/hash"
)

// ParseTagTarget は、ヘッダーを除いた注釈付きタグの中身から、指す先を読み取る。
func ParseTagTarget(content []byte) (target hash.SHA1, targetType ObjectType, err error) {
	// object、type、tag の順に並ぶ。そのあとの tagger は、古いタグにはないことがある
	lines := strings.SplitN(string(content), "\n", 4)
	if len(lines) < 4 {
		return hash.SHA1{}, "", errors.New("invalid tag: header is cut off")
	}
	object, ok := strings.CutPrefix(lines[0], "object ")
	if !ok {
		return hash.SHA1{}, "", errors.New("invalid tag: no object")
	}
	if target, err = hash.Parse(object); err != nil {
		return hash.SHA1{}, "", fmt.Errorf("invalid tag: object: %w", err)
	}
	typeName, ok := strings.CutPrefix(lines[1], "type ")
	if !ok {
		return hash.SHA1{}, "", errors.New("invalid tag: no type")
	}
	targetType = ObjectType(typeName)
	if !targetType.known() {
		return hash.SHA1{}, "", fmt.Errorf("invalid tag: type %q", typeName)
	}
	if !strings.HasPrefix(lines[2], "tag ") {
		return hash.SHA1{}, "", errors.New("invalid tag: no tag name")
	}
	return target, targetType, nil
}
