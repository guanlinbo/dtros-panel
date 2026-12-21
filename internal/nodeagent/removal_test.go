package nodeagent

import "testing"

func TestRemovalsOnly(t *testing.T) {
	a, b, c := member{"a", "1"}, member{"b", "2"}, member{"c", "3"}
	ph := member{"p", "x"}
	for _, tc := range []struct {
		next, applied []member
		want          bool
	}{
		{[]member{a}, []member{a, b}, true},
		{[]member{a, b}, []member{a, b}, true},
		{[]member{a, c}, []member{a, b}, false},
		{[]member{{"a", "rotated"}}, []member{a}, false},
		{[]member{ph}, []member{a}, true},
		{[]member{a}, nil, false},
	} {
		if got := removalsOnly(tc.next, tc.applied, ph); got != tc.want {
			t.Errorf("removalsOnly(%v, %v) = %v", tc.next, tc.applied, got)
		}
	}
}
