package paths

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRemoveFromPath(t *testing.T) {
	t.Run("returns PATH string with matching path removed", func(t *testing.T) {
		got := RemoveFromPath("/foo/bar:/baz/bim:/home/user/bin", "/baz/bim")
		assert.Equal(t, got, "/foo/bar:/home/user/bin")
	})

	t.Run("returns PATH string with multiple matching paths removed", func(t *testing.T) {
		got := RemoveFromPath("/foo/bar:/baz/bim:/baz/bim:/home/user/bin", "/baz/bim")
		assert.Equal(t, got, "/foo/bar:/home/user/bin")
	})

	t.Run("removes equivalent shim paths without rewriting other entries", func(t *testing.T) {
		got := RemoveFromPath("/usr/bin/:/data/shims/:/data//shims:/data/./shims:/data/shims-old::./bin", "/data/shims")
		assert.Equal(t, "/usr/bin/:/data/shims-old::./bin", got)
	})

	t.Run("returns PATH string unchanged when no matching path found", func(t *testing.T) {
		got := RemoveFromPath("/foo/bar:/baz/bim:/home/user/bin", "/path-not-present/")
		assert.Equal(t, got, "/foo/bar:/baz/bim:/home/user/bin")
	})
}
