package objects

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ParseTagTarget(t *testing.T) {
	const h = "ce013625030ba8dba906f756967f9e9ca394464a"
	for _, want := range []ObjectType{ObjectTypeBlob, ObjectTypeTree, ObjectTypeCommit, ObjectTypeTag} {
		target, got, err := ParseTagTarget([]byte("object " + h + "\ntype " + string(want) + "\ntag v1\n\nm\n"))
		require.NoError(t, err)
		assert.Equal(t, h, target.String())
		assert.Equal(t, want, got)
	}

	tests := []struct {
		name    string
		content string
	}{
		{"空", ""},
		{"objectがない", "type commit\ntag v1\n\nm\n"},
		{"objectがハッシュでない", "object x\ntype commit\ntag v1\n\nm\n"},
		{"typeがない", "object " + h + "\ntag v1\ntagger A\n\nm\n"},
		{"typeが知らない種類", "object " + h + "\ntype \x1b[31mcommit\ntag v1\n\nm\n"},
		{"typeで切れている", "object " + h + "\ntype commit\n"},
		{"taggerの途中で切れている", "object " + h + "\ntype commit\ntag v1\ntagger A"},
		{"tagの途中で切れている", "object " + h + "\ntype commit\ntag v1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := ParseTagTarget([]byte(tt.content))
			require.Error(t, err)
			assert.NotContains(t, err.Error(), "\x1b", "端末の制御文字をそのまま出さない")
		})
	}
}
