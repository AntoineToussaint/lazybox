package items

import "slices"

type Pilot struct {
	Workspace, Session, Member, Branch string
	Ref                                Ref
	CI, Comments, Active               bool
	LastCIHead                         string
	LastFailures                       []string
	Reviewers, Seen                    []string
	Remaining                          int
	Status                             string
}

func pilotKey(workspace string, ref Ref) string { return workspace + "\x00" + ref.ID() }
func (s *Store) Pilot(workspace string, ref Ref) (Pilot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.s.Pilots[pilotKey(workspace, ref)]
	p.LastFailures = slices.Clone(p.LastFailures)
	p.Seen = slices.Clone(p.Seen)
	p.Reviewers = slices.Clone(p.Reviewers)
	return p, ok
}
func (s *Store) SavePilot(p Pilot) error {
	return s.update(func(st *state) bool {
		if st.Pilots == nil {
			st.Pilots = map[string]Pilot{}
		}
		st.Pilots[pilotKey(p.Workspace, p.Ref)] = p
		return true
	})
}
