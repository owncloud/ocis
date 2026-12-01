package identity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCS3GetSchoolInfo(t *testing.T) {
	i := &CS3{}

	info, err := i.GetSchoolInfo(context.Background(), []string{"user1", "user2"})
	assert.NoError(t, err)
	assert.Empty(t, info)
}
