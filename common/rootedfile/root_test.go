package rootedfile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sagernet/sing/service/filemanager"
	"github.com/stretchr/testify/require"
)

func TestDefaultRootUsesConfiguredBase(t *testing.T) {
	base := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(base, "receive"), 0o700))
	ctx := WithDefault(context.Background(), base, "", os.Getuid(), os.Getgid())
	root, err := OpenRoot(ctx, "receive")
	require.NoError(t, err)
	defer root.Close()
	file, err := root.OpenFile("received", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	require.NoError(t, file.Close())
	_, err = os.Stat(filepath.Join(base, "receive", "received"))
	require.NoError(t, err)
	_, err = root.OpenFile("../outside", os.O_CREATE|os.O_WRONLY, 0o600)
	require.Error(t, err)
	_, err = os.Stat(filepath.Join(base, "outside"))
	require.True(t, errors.Is(err, os.ErrNotExist))
}

func TestUnsupportedManagerCannotBypassRestrictions(t *testing.T) {
	dir := t.TempDir()
	ctx := filemanager.WithDefault(context.Background(), dir, "", os.Getuid(), os.Getgid())
	_, err := OpenRoot(ctx, dir)
	require.ErrorContains(t, err, "does not support rooted access")
}
