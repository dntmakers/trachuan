package parse

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBaselineRecords_Canonical(t *testing.T) {
	result := &Result{Nodes: []Node{{Citation: "A", Kind: "family", Parent: -1, Ordinal: 0}, {Citation: "A.1", Kind: "control", Parent: 0, Ordinal: 1, PublisherTitle: "Invented", Body: "Example"}}}
	count, whole, records, err := BaselineRecords(result)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	require.Equal(t, "43f6f379107667f0b418fa4999f6babe1de698dcc5f6dca9802fac1e4c4a1383", whole)
	require.Equal(t, []string{"0ea8aff5eeb95ebbc0a2bc238464073b0e4c33782ea6ab62603e888fb313fbed", "2bc12bbff543301370add6fb964ead8624a1dc93fee9d12a36406a21124fce56"}, records)
	result.Nodes[1].Parent = 2
	_, _, _, err = BaselineRecords(result)
	require.Error(t, err)
}
