package dbutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_getRedisOpts(t *testing.T) {
	tcs := []struct {
		url      string
		addr     string
		db       int
		username string
		password string
	}{
		{"redis://localhost:6379", "localhost:6379", 0, "", ""},
		{"redis://localhost:6379/1", "localhost:6379", 1, "", ""},
		{"redis://localhost", "localhost:6379", 0, "", ""},
		{"redis://localhost/1", "localhost:6379", 1, "", ""},
		{"redis://default:secret@localhost:6379/1", "localhost:6379", 1, "default", "secret"},
		{"redis://:secret@localhost/2", "localhost:6379", 2, "", "secret"},
	}
	for _, tc := range tcs {
		opts, err := getRedisOpts(tc.url)
		if err != nil {
			t.Fatal(err)
		}
		assert.Equal(t, tc.addr, opts.Addr)
		assert.Equal(t, tc.db, opts.DB)
		assert.Equal(t, tc.username, opts.Username)
		assert.Equal(t, tc.password, opts.Password)
	}
}

func Test_getRedisOpts_ParseErrorOmitsPassword(t *testing.T) {
	_, err := getRedisOpts("redis://default:secret@localhost:port/0")
	if assert.Error(t, err) {
		assert.NotContains(t, err.Error(), "secret")
	}
}
