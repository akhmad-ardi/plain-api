package lib_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"plain/api/internal/lib"
)

func TestContextHelpers(t *testing.T) {
	t.Run("request ID round trip and nil/missing guards", func(t *testing.T) {
		var nilCtx context.Context
		require.Equal(t, "", lib.RequestIDFromContext(nilCtx))
		require.Equal(t, "", lib.RequestIDFromContext(context.Background()))

		ctx := lib.WithRequestID(context.Background(), "req-123")
		require.Equal(t, "req-123", lib.RequestIDFromContext(ctx))
	})

	t.Run("user ID round trip and nil/empty/missing guards", func(t *testing.T) {
		var nilCtx context.Context
		uid, ok := lib.UserIDFromContext(nilCtx)
		require.False(t, ok)
		require.Empty(t, uid)

		uid, ok = lib.UserIDFromContext(context.Background())
		require.False(t, ok)
		require.Empty(t, uid)

		uid, ok = lib.UserIDFromContext(lib.WithUserID(context.Background(), ""))
		require.False(t, ok)
		require.Empty(t, uid)

		ctx := lib.WithUserID(context.Background(), "11111111-1111-4111-8111-111111111111")
		uid, ok = lib.UserIDFromContext(ctx)
		require.True(t, ok)
		require.Equal(t, "11111111-1111-4111-8111-111111111111", uid)
	})
}
