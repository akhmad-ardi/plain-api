package service_test

import (
	"fmt"
	"math"
	"slices"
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

	t.Run("non-empty column with nil neighbors appends to bottom", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
		}
		plan, err := service.CalculateMovePosition(col, "moving", nil, nil)
		require.NoError(t, err)
		require.False(t, plan.Rebalanced)
		require.Equal(t, 3072.0, plan.NewPosition)
	})

	t.Run("middle neighbor with nil after_id or before_id computes midpoint", func(t *testing.T) {
		col := []model.Task{
			{ID: "a", Position: 1024},
			{ID: "b", Position: 2048},
			{ID: "c", Position: 3072},
		}

		planBeforeB, err := service.CalculateMovePosition(col, "moving", nil, strPtr("b"))
		require.NoError(t, err)
		require.False(t, planBeforeB.Rebalanced)
		require.Equal(t, 1536.0, planBeforeB.NewPosition)

		planAfterA, err := service.CalculateMovePosition(col, "moving", strPtr("a"), nil)
		require.NoError(t, err)
		require.False(t, planAfterA.Rebalanced)
		require.Equal(t, 1536.0, planAfterA.NewPosition)
	})
}

func applyPlanAndVerifyInvariants(
	t *testing.T,
	col []model.Task,
	movingID string,
	plan model.MovePlan,
) []model.Task {
	t.Helper()

	if plan.Rebalanced {
		posByID := make(map[string]float64, len(plan.Updates))
		for _, upd := range plan.Updates {
			posByID[upd.TaskID] = upd.Position
		}
		for i := range col {
			newPos, ok := posByID[col[i].ID]
			require.True(t, ok, "rebalance must assign position for %s", col[i].ID)
			col[i].Position = newPos
		}
	} else {
		for i := range col {
			if col[i].ID == movingID {
				col[i].Position = plan.NewPosition
				break
			}
		}
	}

	slices.SortFunc(col, func(a, b model.Task) int {
		if a.Position < b.Position {
			return -1
		}
		if a.Position > b.Position {
			return 1
		}
		return 0
	})

	seenPos := make(map[float64]struct{}, len(col))
	for i := range col {
		pos := col[i].Position
		require.False(t, math.IsNaN(pos) || math.IsInf(pos, 0), "position must be finite")
		require.Greater(t, pos, 0.0, "position must remain strictly positive")
		_, duplicate := seenPos[pos]
		require.False(t, duplicate, "duplicate position %.12f detected", pos)
		seenPos[pos] = struct{}{}

		if i > 0 {
			require.Less(t, col[i-1].Position, col[i].Position, "positions must stay strictly ascending")
		}
	}

	return col
}

func TestCalculateMovePosition_Stress1000ConsecutiveBetweenSameNeighbors(t *testing.T) {
	col := []model.Task{
		{ID: "card-first", Position: 1024},
		{ID: "card-second", Position: 2048},
		{ID: "card-mover", Position: 3072},
	}

	rebalanceCount := 0
	for step := 1; step <= 1000; step++ {
		// Repeatedly move whichever card sits at index 2 between index 0 and index 1.
		movingID := col[2].ID
		afterID := col[0].ID
		beforeID := col[1].ID

		plan, err := service.CalculateMovePosition(col, movingID, &afterID, &beforeID)
		require.NoError(t, err, fmt.Sprintf("step %d failed", step))
		if plan.Rebalanced {
			rebalanceCount++
		}

		col = applyPlanAndVerifyInvariants(t, col, movingID, plan)
		require.Equal(t, []string{afterID, movingID, beforeID}, []string{col[0].ID, col[1].ID, col[2].ID})
	}

	require.Greater(t, rebalanceCount, 0, "1000 consecutive moves between same neighbors must trigger rebalance")
}

func TestCalculateMovePosition_Stress1000ConsecutiveToTop(t *testing.T) {
	col := []model.Task{
		{ID: "card-1", Position: 1024},
		{ID: "card-2", Position: 2048},
		{ID: "card-3", Position: 3072},
	}

	rebalanceCount := 0
	for step := 1; step <= 1000; step++ {
		movingID := col[2].ID
		topID := col[0].ID
		secondID := col[1].ID

		plan, err := service.CalculateMovePosition(col, movingID, nil, &topID)
		require.NoError(t, err, fmt.Sprintf("step %d failed", step))
		if plan.Rebalanced {
			rebalanceCount++
		}

		col = applyPlanAndVerifyInvariants(t, col, movingID, plan)
		require.Equal(t, []string{movingID, topID, secondID}, []string{col[0].ID, col[1].ID, col[2].ID})
	}

	require.Greater(t, rebalanceCount, 0, "1000 consecutive moves to top must trigger rebalance")
}
