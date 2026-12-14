package parse

import "fmt"

const cisGCPFoundation501SHA = "d0a0c2fba2b650f1dd291499ec3f0fa349447986de4585a551be6c5a9931d969"

func cisBenchmarkPDF(code, version, revision, sourceSHA string, profile cisProfile) PDFParser {
	return PDFParser{
		CitationScheme: "cis-benchmark", EditionCode: code, EditionVersion: version, Revision: revision, SourceSHA: sourceSHA,
		Role: "text", Format: "pdf", Layout: true, BBox: true,
		Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			if sha != sourceSHA {
				return nil, fmt.Errorf("source fingerprint mismatch")
			}
			nodes, err := cisBenchmarkPages(in, sha, profile)
			result, err := finish(nodes, err, expected)
			if err != nil {
				return nil, err
			}
			return result, nil
		},
	}
}
