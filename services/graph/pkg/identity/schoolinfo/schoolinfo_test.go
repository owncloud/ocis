package schoolinfo

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCollectorPutMergesFields(t *testing.T) {
	t.Run("a filled field is kept when a later Put has it empty", func(t *testing.T) {
		c := NewCollector(true)
		c.Put("user1", SchoolInfo{UserClass: []string{"teacher"}, HomeSchool: "school1"})
		c.Put("user1", SchoolInfo{UserClass: nil, HomeSchool: ""})

		got, ok := c.Get("user1")
		assert.True(t, ok)
		assert.Equal(t, SchoolInfo{UserClass: []string{"teacher"}, HomeSchool: "school1"}, got)
	})

	t.Run("an empty field is taken when a later Put has it filled", func(t *testing.T) {
		c := NewCollector(true)
		c.Put("user1", SchoolInfo{UserClass: nil, HomeSchool: ""})
		c.Put("user1", SchoolInfo{UserClass: []string{"student"}, HomeSchool: "school2"})

		got, ok := c.Get("user1")
		assert.True(t, ok)
		assert.Equal(t, SchoolInfo{UserClass: []string{"student"}, HomeSchool: "school2"}, got)
	})

	t.Run("each field is merged independently", func(t *testing.T) {
		c := NewCollector(true)
		c.Put("user1", SchoolInfo{UserClass: []string{"teacher"}, HomeSchool: ""})
		c.Put("user1", SchoolInfo{UserClass: nil, HomeSchool: "school1"})

		got, ok := c.Get("user1")
		assert.True(t, ok)
		assert.Equal(t, SchoolInfo{UserClass: []string{"teacher"}, HomeSchool: "school1"}, got)
	})
}
