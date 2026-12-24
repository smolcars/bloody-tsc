package autoimport

// Size is how many names there are to import.
func (r *Registry) Size() int {
	n := 0
	for _, b := range r.projects {
		n += b.size()
	}
	for _, b := range r.nodeModules {
		n += b.size()
	}
	return n
}

func (b *RegistryBucket) size() int {
	if b.Index == nil {
		return 0
	}
	return len(b.Index.entries)
}
