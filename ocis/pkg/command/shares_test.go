package command

import (
	"errors"
	"fmt"
	"testing"

	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
)

func TestIsGrantNotFoundError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "grant not found status",
			err:  &removeShareError{code: rpc.Code_CODE_NOT_FOUND, message: "remove grant: error: not found: grant not found"},
			want: true,
		},
		{
			name: "wrapped grant not found status",
			err:  fmt.Errorf("cleanup: %w", &removeShareError{code: rpc.Code_CODE_NOT_FOUND, message: "grant not found"}),
			want: true,
		},
		{
			name: "other not found status",
			err:  &removeShareError{code: rpc.Code_CODE_NOT_FOUND, message: "storage provider not found"},
			want: false,
		},
		{
			name: "grant message with internal status",
			err:  &removeShareError{code: rpc.Code_CODE_INTERNAL, message: "grant not found"},
			want: false,
		},
		{
			name: "plain error with grant message",
			err:  errors.New("grant not found"),
			want: false,
		},
		{
			name: "nil error",
			err:  nil,
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isGrantNotFoundError(tt.err); got != tt.want {
				t.Errorf("isGrantNotFoundError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestRemoveShareErrorMessage(t *testing.T) {
	err := &removeShareError{code: rpc.Code_CODE_NOT_FOUND, message: "remove grant: error: not found: grant not found"}
	want := "remove share failed: remove grant: error: not found: grant not found"
	if err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}
