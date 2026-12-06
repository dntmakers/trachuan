package release

func (r *Resolver) ReadyLaw(database string) *Lease {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, lease, _ := r.selectionLocked("vn", database, r.generation, nil, true, nil)
	return lease
}
