package releaseverify

import "testing"

func TestTransportPolicy_UsesEmbeddedValues(t *testing.T) {
	p, err := TransportPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if p.Repository != "ghcr.io/dntmakers/trachuan-corpus-release" || p.Bucket != "trachuan-releases" || p.Region != "ap-singapore-1" || p.Namespace == "" {
		t.Fatal("invalid embedded transport policy")
	}
}
