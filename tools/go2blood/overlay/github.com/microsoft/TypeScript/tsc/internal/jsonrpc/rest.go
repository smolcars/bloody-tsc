package jsonrpc

// Rest returns what has been read of the messages to come.
func (r *Reader) Rest() []byte {
	b, _ := r.r.Peek(r.r.Buffered())
	return b
}
