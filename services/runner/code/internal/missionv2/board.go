package missionv2

func (s *State) recordBoardDelivery(r BoardReceipt) {
	for i, p := range s.BoardReceipts {
		if p.Sequence == r.Sequence && p.Execution == r.Execution {
			s.BoardReceipts[i] = r
			return
		}
	}
	s.BoardReceipts = append(s.BoardReceipts, r)
}
func (s State) BoardDelivery(sequence uint64, execution string) string {
	for _, r := range s.BoardReceipts {
		if r.Sequence == sequence && r.Execution == execution {
			return r.State
		}
	}
	return ""
}

// ForWorker excludes handoffs pinned to a superseded plan, including on retry.
func (p Post) ForWorker(task, digest string) bool {
	return (p.PlanDigest == "" || p.PlanDigest == digest) && (p.Recipient == "all" || p.Recipient == task)
}
