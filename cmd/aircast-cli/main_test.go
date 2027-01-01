package main

import "testing"

func TestOnlyAWordThatIsNoCommandIsRefused(t *testing.T) {
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, 0},
		{[]string{"--help"}, 0},
		{[]string{"--version"}, 0},
		{[]string{"connect", "--help"}, 0},
		{[]string{"conect"}, 2},
		{[]string{"--device", "35f0f949"}, 2},
	} {
		if got := start(c.args); got != c.want {
			t.Errorf("start(%q) = %d, want %d", c.args, got, c.want)
		}
	}
}
