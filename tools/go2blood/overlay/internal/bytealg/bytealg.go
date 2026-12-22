// Package bytealg replaces Go's: the runtime has these functions in Blood.
package bytealg

// MaxLen is the longest pattern that Index accepts. The runtime's search has no limit.
const MaxLen = 1 << 40

const MaxBruteForce = 1 << 40

//blood:rt.native.compare_bytes
func Compare(a, b []byte) int

//blood:rt.Str.cmp
func CompareString(a, b string) int

//blood:rt.native.count_byte
func Count(b []byte, c byte) int

//blood:rt.native.count_byte_str
func CountString(s string, c byte) int

//blood:rt.native.equal_bytes
func Equal(a, b []byte) bool

//blood:rt.native.index_byte
func IndexByte(b []byte, c byte) int

//blood:rt.native.index_byte_str
func IndexByteString(s string, c byte) int

//blood:rt.native.index_bytes
func Index(a, b []byte) int

//blood:rt.native.index_str
func IndexString(a, b string) int

//blood:rt.native.last_index_byte
func LastIndexByte(s []byte, c byte) int

//blood:rt.native.last_index_byte_str
func LastIndexByteString(s string, c byte) int

func Cutover(n int) int { return (n + 16) / 8 }

func MakeNoZero(n int) []byte { return make([]byte, n) }

func IndexRabinKarp[T string | []byte](s, sep T) int { return IndexString(string(s), string(sep)) }

func LastIndexRabinKarp[T string | []byte](s, sep T) int {
	for i := len(s) - len(sep); i >= 0; i-- {
		if string(s[i:i+len(sep)]) == string(sep) {
			return i
		}
	}
	return -1
}
