package releaseverify

import (
	"os"
	"os/user"
	"strconv"
	"testing"
)

func TestAccountHome_IgnoresEnvironment(t *testing.T) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", t.TempDir())
	got, err := accountHome()
	if err != nil || got != account.HomeDir {
		t.Fatalf("account home mismatch: %v", err)
	}
}
