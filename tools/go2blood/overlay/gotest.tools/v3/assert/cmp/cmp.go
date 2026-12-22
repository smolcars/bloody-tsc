// Package cmp replaces gotest.tools/v3/assert/cmp: the comparisons that the tests use, with messages
// that do not need the source of the test.
package cmp

import (
	"errors"
	"fmt"
	"strings"

	"github.com/google/go-cmp/cmp"
)

type Comparison func() Result

type Result interface{ Success() bool }

type StringResult struct {
	success bool
	message string
}

func (r StringResult) Success() bool { return r.success }

func (r StringResult) FailureMessage() string { return r.message }

var ResultSuccess = StringResult{success: true}

func ResultFailure(message string) StringResult { return StringResult{message: message} }

func ResultFromError(err error) Result {
	if err == nil {
		return ResultSuccess
	}
	return ResultFailure(err.Error())
}

func Equal(x, y any) Comparison {
	return func() Result {
		if x == y {
			return ResultSuccess
		}
		a, ok1 := x.(string)
		b, ok2 := y.(string)
		if ok1 && ok2 && strings.Contains(a+b, "\n") {
			return ResultFailure(firstDifference(a, b))
		}
		return ResultFailure(fmt.Sprintf("%v (%T) != %v (%T)", x, x, y, y))
	}
}

// firstDifference shows the first line that differs in two long texts.
func firstDifference(a, b string) string {
	as, bs := strings.Split(a, "\n"), strings.Split(b, "\n")
	i := 0
	for i < len(as) && i < len(bs) && as[i] == bs[i] {
		i++
	}
	line := func(lines []string) string {
		if i < len(lines) {
			return fmt.Sprintf("%q", lines[i])
		}
		return "the end"
	}
	return fmt.Sprintf("the texts differ in line %d of %d and %d:\n- %s\n+ %s", i+1, len(as), len(bs), line(as), line(bs))
}

func DeepEqual(x, y any, opts ...cmp.Option) Comparison {
	return func() Result {
		diff := cmp.Diff(x, y, opts...)
		if diff == "" {
			return ResultSuccess
		}
		return ResultFailure("\n" + diff)
	}
}

func Error(err error, message string) Comparison {
	return func() Result {
		switch {
		case err == nil:
			return ResultFailure("expected an error, got nil")
		case err.Error() != message:
			return ResultFailure(fmt.Sprintf("expected error %q, got %q", message, err))
		}
		return ResultSuccess
	}
}

func ErrorContains(err error, substring string) Comparison {
	return func() Result {
		switch {
		case err == nil:
			return ResultFailure("expected an error, got nil")
		case !strings.Contains(err.Error(), substring):
			return ResultFailure(fmt.Sprintf("expected error to contain %q, got %q", substring, err))
		}
		return ResultSuccess
	}
}

func ErrorIs(actual, expected error) Comparison {
	return func() Result {
		if errors.Is(actual, expected) {
			return ResultSuccess
		}
		return ResultFailure(fmt.Sprintf("error is %v, not %v", actual, expected))
	}
}
