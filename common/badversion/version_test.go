package badversion

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompareSemver(t *testing.T) {
	t.Parallel()

	require.False(t, CompareSemver("1.13.0-rc.4", "1.13.0"))
	require.True(t, CompareSemver("1.13.1", "1.13.0"))
	require.False(t, CompareSemver("v1.13.0", "1.13.0"))
	require.False(t, CompareSemver("1.13.0-", "1.13.0"))
	require.True(t, CompareSemver("1.14.0-alpha.46-xuzhimo.1", "1.14.0-alpha.46-xuzhimo"))
	require.False(t, CompareSemver("1.14.0-alpha.46-xuzhimo", "1.14.0-alpha.46-xuzhimo.1"))
	require.True(t, CompareSemver("1.14.0-alpha.47-xuzhimo", "1.14.0-alpha.46-xuzhimo.9"))
	require.True(t, CompareSemver("1.14.0-xuzhimo.1", "1.14.0-xuzhimo"))
	require.True(t, CompareSemver("1.15.0-beta.2-xuzhimo.1", "1.15.0-beta.2-xuzhimo"))
	require.False(t, CompareSemver("1.15.0-beta.2-xuzhimo", "1.15.0-beta.2-xuzhimo"))
}
