package request

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocal(t *testing.T) {
	ctx := context.TODO()
	b := &Local{filepath.Join(t.TempDir(), "local")}
	testBucket(t, ctx, b)
}

// TestLocal_ListKeys lists the keys under prefixes that end at a directory, in
// the middle of a name, and at a key, and fails for a store that is missing.
func TestLocal_ListKeys(t *testing.T) {
	ctx := context.TODO()
	dir := t.TempDir()
	r := &Local{Directory: dir}
	for _, key := range []string{"a/1.txt", "a/12/1.txt", "a/2.txt", "b/1.txt", "c.txt"} {
		require.NoError(t, r.Upload(ctx, key, strings.NewReader("x")))
	}
	tcs := []struct {
		name   string
		prefix string
		want   []string
	}{
		{"store", "", []string{"a/1.txt", "a/12/1.txt", "a/2.txt", "b/1.txt", "c.txt"}},
		{"directory", "a/", []string{"a/1.txt", "a/12/1.txt", "a/2.txt"}},
		{"part of a name", "a/1", []string{"a/1.txt", "a/12/1.txt"}},
		{"key", "a/1.txt", []string{"a/1.txt"}},
		{"nested directory", "a/12/", []string{"a/12/1.txt"}},
		{"missing directory", "d/", nil},
		{"key in a missing directory", "d/1.txt", nil},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			keys, err := r.ListKeys(ctx, tc.prefix)
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.want, keys)
		})
	}
	t.Run("missing store", func(t *testing.T) {
		missing := &Local{Directory: filepath.Join(dir, "missing")}
		_, err := missing.ListKeys(ctx, "a/1.txt")
		assert.ErrorIs(t, err, os.ErrNotExist)
	})
}
