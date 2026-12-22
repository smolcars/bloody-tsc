// Package diff replaces go-cmp's: it lists the edits that turn one list into another. The original
// searches from both ends with gotos between its loops. This one searches from the start only, so a
// report can show other edits, but two lists are equal here exactly if they are equal there.
package diff

// EditType is one edit. Identity keeps an element, Modified changes one, UniqueX removes and UniqueY adds.
type EditType uint8

const (
	Identity EditType = iota
	UniqueX
	UniqueY
	Modified
)

type EditScript []EditType

func (es EditScript) String() string {
	b := make([]byte, len(es))
	for i, e := range es {
		b[i] = ".XYM"[e]
	}
	return string(b)
}

func (es EditScript) count(t EditType) int {
	n := 0
	for _, e := range es {
		if e == t {
			n++
		}
	}
	return n
}

// Dist is the number of edits that change something.
func (es EditScript) Dist() int { return len(es) - es.count(Identity) }

func (es EditScript) LenX() int { return len(es) - es.count(UniqueY) }

func (es EditScript) LenY() int { return len(es) - es.count(UniqueX) }

// EqualFunc compares the elements ix and iy of the two lists.
type EqualFunc func(ix int, iy int) Result

// Result counts the parts of two elements that are the same and that differ.
type Result struct{ NumSame, NumDiff int }

func BoolResult(b bool) Result {
	if b {
		return Result{NumSame: 1}
	}
	return Result{NumDiff: 2}
}

func (r Result) Equal() bool { return r.NumDiff == 0 }

func (r Result) Similar() bool { return r.NumSame+1 >= r.NumDiff }

// Difference looks for the next pair of equal elements in wider and wider diagonals, and describes what
// is in between. It gives up looking after a number of steps that grows with the lists.
func Difference(nx, ny int, f EqualFunc) (es EditScript) {
	budget := 4 * (nx + ny)
	x, y := 0, 0
	for x < nx && y < ny {
		if f(x, y).Equal() {
			es = append(es, Identity)
			x, y = x+1, y+1
			continue
		}
		toX, toY := nx, ny
	search:
		for sum := 1; sum < nx-x+ny-y; sum++ {
			for dx := max(0, sum-(ny-y-1)); dx <= min(sum, nx-x-1); dx++ {
				if budget == 0 {
					break search
				}
				budget--
				if f(x+dx, y+sum-dx).Equal() {
					toX, toY = x+dx, y+sum-dx
					break search
				}
			}
		}
		for x < toX && y < toY {
			switch r := f(x, y); {
			case r.Equal():
				es = append(es, Identity)
				x, y = x+1, y+1
			case r.Similar():
				es = append(es, Modified)
				x, y = x+1, y+1
			case toX-x >= toY-y:
				es = append(es, UniqueX)
				x++
			default:
				es = append(es, UniqueY)
				y++
			}
		}
		for ; x < toX; x++ {
			es = append(es, UniqueX)
		}
		for ; y < toY; y++ {
			es = append(es, UniqueY)
		}
	}
	for ; x < nx; x++ {
		es = append(es, UniqueX)
	}
	for ; y < ny; y++ {
		es = append(es, UniqueY)
	}
	return es
}
