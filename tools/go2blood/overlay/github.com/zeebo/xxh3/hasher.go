package xxh3

// Hasher hashes what is written to it. The compiler writes little, so it is kept until the end.
type Hasher struct{ data []byte }

func New() *Hasher { return &Hasher{} }

func (h *Hasher) Reset() { h.data = h.data[:0] }

func (h *Hasher) Write(b []byte) (int, error) {
	h.data = append(h.data, b...)
	return len(b), nil
}

func (h *Hasher) WriteString(s string) (int, error) {
	h.data = append(h.data, s...)
	return len(s), nil
}

func (h *Hasher) Sum64() uint64   { return Hash(h.data) }
func (h *Hasher) Sum128() Uint128 { return Hash128(h.data) }
