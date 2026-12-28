package repo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_trustedOwners(t *testing.T) {
	tests := []struct {
		name    string
		euid    int
		sudoUID string
		want    []int
	}{
		{"一般ユーザー", 1000, "", []int{1000}},
		{"root", 0, "", []int{0}},
		{"sudo", 0, "1000", []int{0, 1000}},
		{"rootでなければSUDO_UIDを信用しない", 1000, "1001", []int{1000}},
		{"数字でない", 0, "x", []int{0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, trustedOwners(tt.euid, tt.sudoUID))
		})
	}
}
