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
	head, _, err := cutHeader(string(content))
	if err != nil {
		return hash.SHA1{}, "", fmt.Errorf("invalid tag: %w", err)
	}
	objectLine, rest, _ := strings.Cut(head, "\n")
	typeLine, rest, _ := strings.Cut(rest, "\n")
	object, ok := strings.CutPrefix(objectLine, "object ")
	if !ok {
		return hash.SHA1{}, "", errors.New("invalid tag: no object")
	}
	if target, err = hash.Parse(object); err != nil {
		return hash.SHA1{}, "", fmt.Errorf("invalid tag: object: %w", err)
	}
	typeName, ok := strings.CutPrefix(typeLine, "type ")
	if !ok {
		return hash.SHA1{}, "", errors.New("invalid tag: no type")
	}
	targetType = ObjectType(typeName)
	if !targetType.known() {
		return hash.SHA1{}, "", fmt.Errorf("invalid tag: type %q", typeName)
	}
	if !strings.HasPrefix(rest, "tag ") {
		return hash.SHA1{}, "", errors.New("invalid tag: no tag name")
	}
	return target, targetType, nil
}
