package cksum

import (
	"os/exec"
	"strings"
	"testing"
)

func TestMatchesSystemCksum(t *testing.T) {
	if _, err := exec.LookPath("cksum"); err != nil {
		t.Skip("cksum not installed")
	}
	for _, input := range []string{"", "a", "Album & Friends", strings.Repeat("абвгд\n", 300)} {
		cmd := exec.Command("cksum")
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		f := strings.Fields(string(out))
		if got := String([]byte(input)); got != f[0]+":"+f[1] {
			t.Errorf("cksum(%q) = %s, want %s:%s", input, got, f[0], f[1])
		}
	}
}
