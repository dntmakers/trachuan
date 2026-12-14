package parse

import "fmt"

const cisAWSFoundations710SHA = "862aebea4527a887f62ca4a829b0cf16ea90992f47d6afbc93500cb27497bc3a"

const cisGCPFoundation501SHA = "d0a0c2fba2b650f1dd291499ec3f0fa349447986de4585a551be6c5a9931d969"

const cisOCIFoundations312SHA = "a15e9005d275431449d79b34072a52c543caf42cbe1cb6aa0a12f2691a02ce2c"

func cisBenchmarkPDF(code, version, revision, sourceSHA string, profile cisProfile) PDFParser {
	return PDFParser{
		CitationScheme: "cis-benchmark", EditionCode: code, EditionVersion: version, Revision: revision, SourceSHA: sourceSHA,
		Role: "text", Format: "pdf", Layout: true, BBox: true,
		Parse: func(in PDFInputs, sha string, expected *int) (*Result, error) {
			if (profile.text.database || sha == cisAzureDatabase201SHA) && (code != "cisbenchazuredatabase" || version != "v2.0.1" || revision != "1") {
				return nil, fmt.Errorf("source fingerprint mismatch")
			}
			if (profile.text.compute || sha == cisAzureCompute201SHA) && (code != "cisbenchazurecompute" || version != "v2.0.1" || revision != "1") {
				return nil, fmt.Errorf("source fingerprint mismatch")
			}
			if sha != sourceSHA || (profile.text.azure || sha == cisAzureFoundations700SHA) && (code != "cisbenchazurefoundations" || version != "v7.0.0") {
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
