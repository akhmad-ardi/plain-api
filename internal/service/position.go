package service

import (
	"math"
	"slices"

	"plain/api/internal/model"
)

const (
	// PositionStep is the standard spacing between adjacent Kanban cards.
	PositionStep = 1024.0
	// PositionEpsilon triggers full-column rebalancing when two cards grow closer than 1e-6.
	PositionEpsilon = 0.000001
	invalidMoveMsg  = "Posisi tujuan tidak valid"
)

// CalculateMovePosition computes the fractional position for movingTaskID inside the destination column
// or returns a full-column rebalance plan when spacing drops below PositionEpsilon.
func CalculateMovePosition(
	columnTasks []model.Task,
	movingTaskID string,
	afterID, beforeID *string,
) (model.MovePlan, error) {
	others := make([]model.Task, 0, len(columnTasks))
	for _, t := range columnTasks {
		if t.ID != movingTaskID {
			others = append(others, t)
		}
	}
	slices.SortFunc(others, func(a, b model.Task) int {
		if a.Position < b.Position {
			return -1
		}
		if a.Position > b.Position {
			return 1
		}
		return 0
	})

	afterIdx, beforeIdx, err := resolveNeighborIndices(others, afterID, beforeID)
	if err != nil {
		return model.MovePlan{}, err
	}

	candidate, insertIdx, needRebalance := computeCandidatePosition(others, afterIdx, beforeIdx)
	if !needRebalance {
		return model.MovePlan{
			NewPosition: candidate,
			Rebalanced:  false,
		}, nil
	}

	return buildRebalancePlan(others, movingTaskID, insertIdx), nil
}

func resolveNeighborIndices(others []model.Task, afterID, beforeID *string) (int, int, error) {
	afterIdx := -1
	beforeIdx := -1

	if afterID != nil {
		afterIdx = slices.IndexFunc(others, func(t model.Task) bool {
			return t.ID == *afterID
		})
		if afterIdx == -1 {
			return -1, -1, model.NewValidationError(invalidMoveMsg)
		}
	}

	if beforeID != nil {
		beforeIdx = slices.IndexFunc(others, func(t model.Task) bool {
			return t.ID == *beforeID
		})
		if beforeIdx == -1 {
			return -1, -1, model.NewValidationError(invalidMoveMsg)
		}
	}

	if afterID != nil && beforeID != nil && afterIdx >= beforeIdx {
		return -1, -1, model.NewValidationError(invalidMoveMsg)
	}

	return afterIdx, beforeIdx, nil
}

func computeCandidatePosition(
	others []model.Task,
	afterIdx, beforeIdx int,
) (candidate float64, insertIdx int, needRebalance bool) {
	switch {
	case afterIdx == -1 && beforeIdx == -1:
		if len(others) == 0 {
			return PositionStep, 0, false
		}
		return others[len(others)-1].Position + PositionStep, len(others), false

	case afterIdx == -1 && beforeIdx != -1:
		beforePos := others[beforeIdx].Position
		candidate = beforePos / 2.0
		if beforePos <= 0 || candidate < PositionEpsilon || candidate >= beforePos {
			return 0, beforeIdx, true
		}
		if beforeIdx > 0 {
			prevPos := others[beforeIdx-1].Position
			if math.Abs(beforePos-prevPos) < PositionEpsilon || candidate <= prevPos {
				return 0, beforeIdx, true
			}
			mid := (prevPos + beforePos) / 2.0
			if mid <= prevPos || mid >= beforePos {
				return 0, beforeIdx, true
			}
			return mid, beforeIdx, false
		}
		return candidate, 0, false

	case afterIdx != -1 && beforeIdx == -1:
		afterPos := others[afterIdx].Position
		if afterIdx < len(others)-1 {
			nextPos := others[afterIdx+1].Position
			if math.Abs(nextPos-afterPos) < PositionEpsilon {
				return 0, afterIdx + 1, true
			}
			mid := (afterPos + nextPos) / 2.0
			if mid <= afterPos || mid >= nextPos {
				return 0, afterIdx + 1, true
			}
			return mid, afterIdx + 1, false
		}
		return afterPos + PositionStep, len(others), false

	default:
		afterPos := others[afterIdx].Position
		beforePos := others[beforeIdx].Position
		candidate = (afterPos + beforePos) / 2.0
		if math.Abs(beforePos-afterPos) < PositionEpsilon || candidate <= afterPos || candidate >= beforePos {
			return 0, afterIdx + 1, true
		}
		return candidate, afterIdx + 1, false
	}
}

func buildRebalancePlan(others []model.Task, movingTaskID string, insertIdx int) model.MovePlan {
	orderedIDs := make([]string, 0, len(others)+1)
	for i := 0; i < insertIdx; i++ {
		orderedIDs = append(orderedIDs, others[i].ID)
	}
	orderedIDs = append(orderedIDs, movingTaskID)
	for i := insertIdx; i < len(others); i++ {
		orderedIDs = append(orderedIDs, others[i].ID)
	}

	updates := make([]model.PositionUpdate, len(orderedIDs))
	var newPos float64
	for i, id := range orderedIDs {
		pos := float64(i+1) * PositionStep
		updates[i] = model.PositionUpdate{
			TaskID:   id,
			Position: pos,
		}
		if id == movingTaskID {
			newPos = pos
		}
	}

	return model.MovePlan{
		NewPosition: newPos,
		Rebalanced:  true,
		Updates:     updates,
	}
}
