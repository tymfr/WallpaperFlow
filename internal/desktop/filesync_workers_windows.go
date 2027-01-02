package desktop

import (
	"context"
	"fmt"
	"sync"
)

func (t syncTask) workerLimit() int {
	if t.RemoteWorkers <= 0 {
		return 4
	}
	return min(8, t.RemoteWorkers)
}

// A lane owns both connections, directory caches and its copy buffer. FTP
// commands and their data responses must never interleave on one session.
type remotePool struct {
	lanes   []*remoteRun
	limit   int
	results sync.Mutex
}

func (w *remoteRun) connect() error {
	for i, dir := range []string{w.task.A, w.task.B} {
		ep := w.task.Ends[i]
		s, err := openStore(w.ctx, ep, dir)
		if err != nil {
			w.close()
			return fmt.Errorf("%s：%w", ep.label(), err)
		}
		w.side[i] = s
	}
	return nil
}

func (w *remoteRun) close() {
	for _, s := range w.side {
		if s != nil {
			s.close()
		}
	}
}

func (w *remoteRun) parallel(n int, job func(*remoteRun, int) error) error {
	if n == 0 {
		return w.ctx.Err()
	}
	p := w.pool
	for len(p.lanes) < min(n, p.limit) {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		lane := &remoteRun{ctx: w.ctx, task: w.task, result: w.result, pool: p,
			meter: &syncMeter{parent: w.meter}, fromPreview: w.fromPreview}
		if err := lane.connect(); err != nil {
			// A server may impose a per-user session cap. Keep authenticated
			// lanes and don't keep retrying a rejected connection this run.
			p.limit = len(p.lanes)
			break
		}
		p.lanes = append(p.lanes, lane)
	}
	count := min(n, len(p.lanes))
	w.meter.workers(count)
	if count == 1 {
		for i := 0; i < n; i++ {
			if err := w.ctx.Err(); err != nil {
				return err
			}
			if err := job(w, i); err != nil {
				return err
			}
		}
		return nil
	}
	// On a job error stop handing out work, but allow other in-flight
	// operations to finish publication or rollback. User cancellation and
	// permission revocation still interrupt all network connections.
	dispatch, stop := context.WithCancelCause(w.ctx)
	defer stop(nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	next := 0
	for _, lane := range p.lanes[:count] {
		wg.Go(func() {
			for {
				mu.Lock()
				if next >= n || dispatch.Err() != nil {
					mu.Unlock()
					return
				}
				i := next
				next++
				mu.Unlock()
				if err := job(lane, i); err != nil {
					stop(err)
					return
				}
			}
		})
	}
	wg.Wait()
	return context.Cause(dispatch)
}

func (w *remoteRun) execute() error {
	rows := w.result.plan.Rows
	w.meter.applying(len(rows))
	if len(rows) == 0 {
		return w.ctx.Err()
	}
	// Version naming probes both trees. Alias targets and deletions may
	// overlap another change, so only parallelize independent file copies.
	var copies, serial []int
	for i, c := range rows {
		if (c.Action == "新增" || c.Action == "更新") && !c.KeepBoth && c.Left.Path == c.Right.Path {
			copies = append(copies, i)
		} else {
			serial = append(serial, i)
		}
	}
	if err := w.parallel(len(copies), func(lane *remoteRun, i int) error {
		return lane.apply(rows[copies[i]])
	}); err != nil {
		return err
	}
	if len(serial) > 0 {
		w.meter.workers(1)
	}
	for _, i := range serial {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		if err := w.apply(rows[i]); err != nil {
			return err
		}
	}
	return nil
}
