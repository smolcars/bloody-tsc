// Package assert replaces gotest.tools/v3/assert: the same verdicts, with simpler messages. The real
// one reads the source file of the test to print the expressions.
package assert

import (
	"fmt"
	"reflect"

	gocmp "github.com/google/go-cmp/cmp"
	"gotest.tools/v3/assert/cmp"
)

type BoolOrComparison any

type TestingT interface {
	FailNow()
	Fail()
	Log(args ...any)
}

func Assert(t TestingT, comparison BoolOrComparison, msgAndArgs ...any) {
	if !eval(t, comparison, msgAndArgs) {
		t.FailNow()
	}
}

func Check(t TestingT, comparison BoolOrComparison, msgAndArgs ...any) bool {
	if !eval(t, comparison, msgAndArgs) {
		t.Fail()
		return false
	}
	return true
}

func NilError(t TestingT, err error, msgAndArgs ...any) { Assert(t, err, msgAndArgs...) }

func Equal(t TestingT, x, y any, msgAndArgs ...any) { Assert(t, cmp.Equal(x, y), msgAndArgs...) }

func DeepEqual(t TestingT, x, y any, opts ...gocmp.Option) { Assert(t, cmp.DeepEqual(x, y, opts...)) }

func Error(t TestingT, err error, expected string, msgAndArgs ...any) {
	Assert(t, cmp.Error(err, expected), msgAndArgs...)
}

func ErrorContains(t TestingT, err error, substring string, msgAndArgs ...any) {
	Assert(t, cmp.ErrorContains(err, substring), msgAndArgs...)
}

func ErrorIs(t TestingT, err error, expected error, msgAndArgs ...any) {
	Assert(t, cmp.ErrorIs(err, expected), msgAndArgs...)
}

// eval says whether a comparison holds, and logs a message if not.
func eval(t TestingT, comparison any, msgAndArgs []any) bool {
	message := ""
	switch check := comparison.(type) {
	case nil:
		return true
	case bool:
		if check {
			return true
		}
		message = "expression is false"
	case func() (bool, string):
		ok, text := check()
		if ok {
			return true
		}
		message = text
	case error:
		if v := reflect.ValueOf(check); v.Kind() == reflect.Pointer && v.IsNil() {
			message = fmt.Sprintf("error is not nil: error has type %T", check)
		} else {
			message = "error is not nil: " + check.Error()
		}
	case cmp.Comparison:
		return report(t, check(), msgAndArgs)
	case func() cmp.Result:
		return report(t, check(), msgAndArgs)
	default:
		message = fmt.Sprintf("invalid Comparison: %v (%T)", check, check)
	}
	return report(t, cmp.ResultFailure(message), msgAndArgs)
}

func report(t TestingT, r cmp.Result, msgAndArgs []any) bool {
	if r.Success() {
		return true
	}
	message := "assertion failed: "
	if r, ok := r.(cmp.StringResult); ok {
		message += r.FailureMessage()
	}
	if len(msgAndArgs) > 0 {
		if format, ok := msgAndArgs[0].(string); ok {
			message += ": " + fmt.Sprintf(format, msgAndArgs[1:]...)
		} else {
			message += ": " + fmt.Sprint(msgAndArgs...)
		}
	}
	t.Log(message)
	return false
}
