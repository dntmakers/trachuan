//go:build ort

package onnx

import (
	"os"
	"os/exec"
	"testing"
)

func TestLibraryVersion_BeforeModelSession(t *testing.T) {
	if os.Getenv("QUERYEMBED_VERSION_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLibraryVersion_BeforeModelSession$")
		cmd.Env = append(os.Environ(), "QUERYEMBED_VERSION_CHILD=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("version subprocess: %v\n%s", err, output)
		}
		return
	}
	library := testOptions(t).LibraryPath
	version, err := LibraryVersion(library)
	if err != nil || version != "1.31.1" {
		t.Fatalf("LibraryVersion = %q, %v", version, err)
	}
	version, err = LibraryVersion(library + ".different")
	if err == nil || version != "" {
		t.Fatalf("LibraryVersion with different path = %q, %v", version, err)
	}
}
