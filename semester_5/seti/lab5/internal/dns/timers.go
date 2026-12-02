package dns

import "time"

type requestTimers []*pendingRequest

func (r *pendingRequest) nextDeadline() time.Time {
	if !r.retryAt.IsZero() && r.retryAt.Before(r.deadline) {
		return r.retryAt
	}

	return r.deadline
}

func (q requestTimers) Len() int {
	return len(q)
}

func (q requestTimers) Less(i, j int) bool {
	return q[i].nextDeadline().Before(q[j].nextDeadline())
}

func (q requestTimers) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]

	q[i].timerIndex = i
	q[j].timerIndex = j
}

func (q *requestTimers) Push(value any) {
	r := value.(*pendingRequest)

	r.timerIndex = len(*q)

	*q = append(*q, r)
}

func (q *requestTimers) Pop() any {
	old := *q
	n := len(old) - 1

	r := old[n]

	old[n] = nil
	*q = old[:n]

	r.timerIndex = -1

	return r
}
