package parse

import "testing"

func TestCISBenchmark_GCPLabelLines(t *testing.T) {
	cisTestLabelLines(t, cisGCPFoundation501(), cisLabelLines{10.379999999999995, 9.899999999999977, "80500a7b475de0a042817afb3ba2b03b0e992cc64b7af48a8bb59074c0bcf786"})
}
