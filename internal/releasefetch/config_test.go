package releasefetch

import (
	"context"
	"strings"
	"testing"
)

func TestFetch_RejectsConfiguredWrongEndpoint(t *testing.T) {
	t.Setenv("OCI_S3_ENDPOINT", "https://other.invalid")
	err := Fetch(context.Background(), Request{Country: "xx"})
	if err == nil || !strings.Contains(err.Error(), "OCI S3 endpoint differs") {
		t.Fatalf("unexpected result: %v", err)
	}
}
func TestEndpoint_UsesPolicyLocation(t *testing.T) {
	want := "https://namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com"
	for _, input := range []string{"", want} {
		got, err := policyEndpoint("namespace", "ap-singapore-1", input)
		if err != nil || got != want {
			t.Fatalf("endpoint %q: %v", got, err)
		}
	}
	for _, bad := range []string{"http://namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com", "https://other.compat.objectstorage.ap-singapore-1.oraclecloud.com", "https://namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com:443", "https://namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com/", "https://user@namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com", "https://namespace.compat.objectstorage.ap-singapore-1.oraclecloud.com?x=1"} {
		if _, err := policyEndpoint("namespace", "ap-singapore-1", bad); err == nil {
			t.Fatalf("accepted unexpected endpoint %q", bad)
		}
	}
}
