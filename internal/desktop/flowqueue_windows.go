package desktop

import (
	"errors"
	"slices"
)

const flowQueueSize = 5

type flowStep struct {
	paths photoSet
	// Includes forward entries skipped because they are identical after locking.
	consume int
}

// Forward history comes first. Only reserve the missing tail, using the
// preceding group for ranking. Repainting never reshuffles a reserved group.
func (p *playlist) flowSteps(count int) []flowStep {
	if count < 1 || len(p.shown) != count {
		return nil
	}
	p.scoreReservations()
	if len(p.pending) != 0 && len(p.pending) != count {
		p.clearPending()
	}
	steps := make([]flowStep, 0, flowQueueSize)
	prev := p.shown
	used := 0
	for i := len(p.forward) - 1; i >= 0 && len(steps) < flowQueueSize; i-- {
		used++
		group := p.constrain(p.forward[i])
		if validSet(group, count) && !slices.Equal(group, prev) {
			steps = append(steps, flowStep{group, used})
			prev = group
		}
	}
	for pos := 0; len(steps) < flowQueueSize; pos++ {
		var group photoSet
		switch {
		case pos == 0 && len(p.pending) > 0:
			group = p.pending
		case pos > 0 && pos <= len(p.future):
			group = p.future[pos-1]
		default:
			trial := *p
			trial.shown, trial.last = prev, prev[0]
			var err error
			group, err = trial.selectSet(count, p.locks, steps...)
			p.queue, p.deck, p.rounds = trial.queue, trial.deck, trial.rounds
			if err != nil {
				return steps
			}
			if pos == 0 {
				p.pending = group
			} else {
				p.future = append(p.future, group)
			}
		}
		used++
		group = p.constrain(group)
		if !validSet(group, count) {
			break
		}
		steps = append(steps, flowStep{group, used})
		prev = group
	}
	return steps
}

func flowSelection() (int, []flowStep) {
	n, slot := screenCount(), flowSlot()
	if privateMode() || wall == nil || len(wall.shown) != n || slot < 0 || slot >= n {
		return 0, nil
	}
	wall.cleanLocks(n)
	if wall.locks[slot] != "" {
		return 0, nil
	}
	return slot, wall.flowSteps(n)
}

func flowUpcoming() []string {
	slot, steps := flowSelection()
	var paths []string
	for _, step := range steps {
		paths = append(paths, step.paths[slot])
	}
	return paths
}

// A jump applies exactly one group. Only the group the user actually saw
// enters history, and a failed apply leaves all reservations intact.
func flowJump(index int) error {
	_, steps := flowSelection()
	if index < 0 || index >= len(steps) {
		return errors.New("当前没有可播放的队列项。")
	}
	step := steps[index]
	previous := wall.shown
	if err := applyCurrentGroup(step.paths); err != nil {
		return err
	}
	for range step.consume {
		wall.discard(false)
	}
	wall.remember(step.paths)
	updateNavigation()
	updateWallpaperStatus()
	afterChange(previous)
	return nil
}
