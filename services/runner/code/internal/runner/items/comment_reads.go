package items

// CommentRead stores the observed revision. A GitHub edit makes the comment unread.
func (s *Store) CommentRead(ref Ref, key, version string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return version != "" && s.s.CommentReads[ref.ID()+"\x00"+key] == version
}
func (s *Store) MarkComment(ref Ref, key, version string, read bool) error {
	return s.update(func(st *state) bool {
		id := ref.ID() + "\x00" + key
		if !read {
			if st.CommentReads[id] != version {
				return false
			}
			delete(st.CommentReads, id)
			return true
		}
		if st.CommentReads[id] == version {
			return false
		}
		if st.CommentReads == nil {
			st.CommentReads = map[string]string{}
		}
		st.CommentReads[id] = version
		return true
	})
}
