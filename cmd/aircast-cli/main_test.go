package main

import "testing"

func TestOnlyAWordThatIsNoCommandIsUnknown(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"-version"}, false},
		{[]string{"--device", "35f0f949"}, false},
		{[]string{"check"}, false},
		{[]string{"chek"}, true},
	} {
		if got := unknownCommand(c.args); got != c.want {
			t.Errorf("unknownCommand(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}
