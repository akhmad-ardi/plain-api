package service_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"plain/api/internal/model"
	"plain/api/internal/service"
)

func strPtr(s string) *string {
	return &s
}

func TestCalculateMovePosition_AllCases(t *testing.T) {
	t.Run("empty column sets 1024", func(t *testing.T) {
		plan, err := service.CalculateMovePosition(nil, "moving", nil, nil)
		require.NoError(t, err)
		require.False(t, plan.Rebalanced)
		require.Equal(t, 1024.0, plan.NewPosition)
	})

	t.Run("top of column halves before position", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
		}
		plan, err := service.CalculateMovePosition(col, "moving", nil, strPtr("a"))
		require.NoError(t, err)
		require.False(t, plan.Rebalanced)
		require.Equal(t, 512.0, plan.NewPosition)
	})

	t.Run("bottom of column adds 1024", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
		}
		plan, err := service.CalculateMovePosition(col, "moving", strPtr("b"), nil)
		require.NoError(t, err)
		require.False(t, plan.Rebalanced)
		require.Equal(t, 3072.0, plan.NewPosition)
	})

	t.Run("between two cards averages positions", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
		}
		plan, err := service.CalculateMovePosition(col, "moving", strPtr("a"), strPtr("b"))
		require.NoError(t, err)
		require.False(t, plan.Rebalanced)
		require.Equal(t, 1536.0, plan.NewPosition)
	})

	t.Run("rebalances when gap between neighbors is below epsilon", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 100.0},
			{ID: "b", Position: 100.0 + 0.0000005},
			{ID: "c", Position: 2048.0},
		}
		plan, err := service.CalculateMovePosition(col, "moving", strPtr("a"), strPtr("b"))
		require.NoError(t, err)
		require.True(t, plan.Rebalanced)
		require.Equal(t, 2048.0, plan.NewPosition)
		require.Equal(t, []model.PositionUpdate{
			{TaskID: "a", Position: 1024},
			{TaskID: "moving", Position: 2048},
			{TaskID: "b", Position: 3072},
			{TaskID: "c", Position: 4096},
		}, plan.Updates)
	})

	t.Run("rebalances when inserting at top yields value below epsilon", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 0.0000015},
			{ID: "b", Position: 1024},
		}
		plan, err := service.CalculateMovePosition(col, "moving", nil, strPtr("a"))
		require.NoError(t, err)
		require.True(t, plan.Rebalanced)
		require.Equal(t, 1024.0, plan.NewPosition)
		require.Equal(t, []model.PositionUpdate{
			{TaskID: "moving", Position: 1024},
			{TaskID: "a", Position: 2048},
			{TaskID: "b", Position: 3072},
		}, plan.Updates)
	})

	t.Run("rejects missing or reversed neighbor IDs", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
		}

		_, err := service.CalculateMovePosition(col, "moving", strPtr("missing"), nil)
		require.ErrorIs(t, err, model.ErrValidation)

		_, err = service.CalculateMovePosition(col, "moving", nil, strPtr("missing"))
		require.ErrorIs(t, err, model.ErrValidation)

		_, err = service.CalculateMovePosition(col, "moving", strPtr("b"), strPtr("a"))
		require.ErrorIs(t, err, model.ErrValidation)
	})
}
