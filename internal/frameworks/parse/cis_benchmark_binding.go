package parse

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"
)

const cisAWSFoundations710SHA = "862aebea4527a887f62ca4a829b0cf16ea90992f47d6afbc93500cb27497bc3a"

const cisGCPFoundation501SHA = "d0a0c2fba2b650f1dd291499ec3f0fa349447986de4585a551be6c5a9931d969"

const cisOCIFoundations312SHA = "a15e9005d275431449d79b34072a52c543caf42cbe1cb6aa0a12f2691a02ce2c"

type cisBenchmarkBinding struct {
	code, version, revision, sha string
	profile                      cisProfile
}

type cisBenchmarkSpec struct {
	id, sha, code, version, revision string
	profile                          func() cisProfile
}

type cisBindingCheck struct {
	id, code, version, sha             string
	access, scheme, amends, supersedes string
	expectedID                         string
	ordinal                            int
	checkEdition, checkSource          bool
	checkRegistry                      bool
}

func cisKnownBenchmarks() [11]cisBenchmarkSpec {
	return [11]cisBenchmarkSpec{
		{"cisbenchgcpfoundation-v5-0-1-pdf", cisGCPFoundation501SHA, "cisbenchgcpfoundation", "v5.0.1", "4", cisGCPFoundation501},
		{"cisbenchawsfoundations-v7-1-0-pdf", cisAWSFoundations710SHA, "cisbenchawsfoundations", "v7.1.0", "2", cisAWSFoundations710},
		{"cisbenchocifoundations-v3-1-2-pdf", cisOCIFoundations312SHA, "cisbenchocifoundations", "v3.1.2", "2", cisOCIFoundations312},
		{"cisbenchazurefoundations-v7-0-0-pdf", cisAzureFoundations700SHA, "cisbenchazurefoundations", "v7.0.0", "2", cisAzureFoundations700},
		{"cisbenchazureaiml-v1-0-0-pdf", cisAzureAIML100SHA, "cisbenchazureaiml", "v1.0.0", "1", cisAzureAIML100},
		{"cisbenchazurecompute-v2-0-1-pdf", cisAzureCompute201SHA, "cisbenchazurecompute", "v2.0.1", "1", cisAzureCompute201},
		{"cisbenchazuredatabase-v2-0-1-pdf", cisAzureDatabase201SHA, "cisbenchazuredatabase", "v2.0.1", "1", cisAzureDatabase201},
		{"cisbenchazurestorage-v2-0-1-pdf", cisAzureStorage201SHA, "cisbenchazurestorage", "v2.0.1", "1", cisAzureStorage201},
		{"cisbenchawscompute-v2-0-1-pdf", cisAWSCompute201SHA, "cisbenchawscompute", "v2.0.1", "1", cisAWSCompute201},
		{"cisbenchawsstorage-v1-0-1-pdf", cisAWSStorage101SHA, "cisbenchawsstorage", "v1.0.1", "1", cisAWSStorage101},
		{"cisbenchawsdatabase-v2-1-1-pdf", cisAWSDatabase211SHA, "cisbenchawsdatabase", "v2.1.1", "1", cisAWSDatabase211},
	}
}

type cisPins struct {
	fieldPresence, headerBands, historyLimit, fieldSubhead, labelLines bool
}

func (p cisProfile) pins() cisPins {
	return cisPins{
		fieldPresence: p.text.fieldSHA != "",
		headerBands:   p.summary.headerPinned(),
		historyLimit:  p.regions.historyLimit != 0,
		fieldSubhead:  len(p.text.subheads) != 0,
		labelLines:    p.text.labelLines.sha != "",
	}
}

func cisBenchmarkProfileMatches(sha string, profile cisProfile) bool {
	for _, spec := range cisKnownBenchmarks() {
		if sha == spec.sha {
			return reflect.DeepEqual(profile, spec.profile())
		}
		if reflect.DeepEqual(profile, spec.profile()) {
			return false
		}
	}
	return profile.pins() == (cisPins{}) && !profile.text.aws && !profile.text.oci && !profile.text.azure && !profile.text.aiml && !profile.text.compute && !profile.text.database && !profile.text.storage
}

func resolveCISBinding(p PDFParser, check cisBindingCheck) (bool, error) {
	validDigest := func(value string) bool {
		return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
	}
	if (p.SourceSHA != "" && !validDigest(p.SourceSHA)) || (check.checkSource && !validDigest(check.sha)) {
		return false, fmt.Errorf("invalid benchmark parser binding")
	}
	if p.cisBinding != nil && (p.Parse != nil || p.Catalog != nil || p.parseCallback != nil || p.catalogCallback != nil || !cisBenchmarkProfileMatches(p.cisBinding.sha, p.cisBinding.profile)) {
		return false, fmt.Errorf("invalid benchmark parser binding")
	}
	var matched cisBenchmarkSpec
	found := false
	for _, spec := range cisKnownBenchmarks() {
		b := p.cisBinding
		claimed := (check.id != "" && check.id == spec.id) || p.SourceSHA == spec.sha ||
			(p.EditionCode == spec.code && p.EditionVersion == spec.version) ||
			(check.checkEdition && check.code == spec.code && check.version == spec.version) ||
			(check.checkSource && check.sha == spec.sha) ||
			(b != nil && (b.sha == spec.sha || (b.code == spec.code && b.version == spec.version)))
		if !claimed {
			continue
		}
		if found && matched.id != spec.id {
			return false, fmt.Errorf("invalid benchmark parser binding")
		}
		matched, found = spec, true
	}
	if check.checkRegistry && (found || check.expectedID != "" || p.CitationScheme == "cis-benchmark" || check.scheme == "cis-benchmark") {
		if check.access != "licensed" || check.scheme != "cis-benchmark" || (check.id != "" && p.CitationScheme != "cis-benchmark") || (check.expectedID != "" && check.id != check.expectedID) ||
			(p.CitationScheme == "cis-benchmark" && (p.EditionCode != check.code || p.EditionVersion != check.version || ((p.AmendsCode == "") != (check.amends == "")) || (p.AmendsCode != "" && (p.AmendsCode != check.code || p.AmendsVersion != check.amends)) || (p.FirstEdition && (check.ordinal != 1 || check.amends != "" || check.supersedes != "")))) {
			return false, fmt.Errorf("invalid benchmark parser binding")
		}
	}
	if !found {
		return false, nil
	}
	b := p.cisBinding
	if (check.id != "" && check.id != matched.id) ||
		(check.checkEdition && (check.code != matched.code || check.version != matched.version)) ||
		(check.checkSource && check.sha != matched.sha) ||
		p.SourceSHA != matched.sha || p.EditionCode != matched.code || p.EditionVersion != matched.version || p.Revision != matched.revision ||
		p.CitationScheme != "cis-benchmark" || !p.FirstEdition || p.Role != "text" || p.Format != "pdf" || !p.Layout || !p.BBox || p.OCRPages ||
		p.Replacement != 0 || p.ReplacementCount != 0 || p.AmendsCode != "" || p.AmendsVersion != "" ||
		b == nil || b.sha != matched.sha || b.code != matched.code || b.version != matched.version || b.revision != matched.revision || !cisBenchmarkProfileMatches(matched.sha, b.profile) {
		return false, fmt.Errorf("invalid benchmark parser binding")
	}
	return true, nil
}

type parseRequest struct {
	name, code, version, sha string
	inputs                   PDFInputs
	data                     []byte
	expected                 *int
	catalog, checkEdition    bool
}

func (t Table) dispatch(r parseRequest) (*Result, error) {
	p, ok := t.parser(r.name)
	if !ok {
		return nil, fmt.Errorf("unknown parser")
	}
	sha := r.sha
	if r.catalog {
		sha = fmt.Sprintf("%x", sha256.Sum256(r.data))
	}
	if _, err := resolveCISBinding(p, cisBindingCheck{id: r.name, code: r.code, version: r.version, sha: sha, checkEdition: r.checkEdition, checkSource: true}); err != nil {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	if r.catalog {
		callback := p.Catalog
		if callback == nil {
			callback = p.catalogCallback
		}
		if callback == nil {
			return nil, fmt.Errorf("unknown parser")
		}
		return callback(r.data, r.code, r.version, r.expected)
	}
	if p.cisBinding != nil {
		return p.cisBinding.parse(r.inputs, sha, r.expected)
	}
	callback := p.Parse
	if callback == nil {
		callback = p.parseCallback
	}
	if callback == nil {
		return nil, fmt.Errorf("unknown parser")
	}
	return callback(r.inputs, sha, r.expected)
}

func (b *cisBenchmarkBinding) parse(in PDFInputs, sha string, expected *int) (*Result, error) {
	p := PDFParser{cisBinding: b, CitationScheme: "cis-benchmark", FirstEdition: true, SourceSHA: b.sha, EditionCode: b.code, EditionVersion: b.version, Revision: b.revision, Role: "text", Format: "pdf", Layout: true, BBox: true}
	if sha != b.sha {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	if _, err := resolveCISBinding(p, cisBindingCheck{sha: sha, checkSource: true}); err != nil {
		return nil, fmt.Errorf("source fingerprint mismatch")
	}
	nodes, err := cisBenchmarkPages(in, sha, b.profile)
	result, err := finish(nodes, err, expected)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func cisBenchmarkPDF(code, version, revision, sourceSHA string, profile cisProfile) PDFParser {
	binding := &cisBenchmarkBinding{code: code, version: version, revision: revision, sha: sourceSHA, profile: profile}
	return PDFParser{
		cisBinding:     binding,
		CitationScheme: "cis-benchmark", FirstEdition: true, EditionCode: code, EditionVersion: version, Revision: revision, SourceSHA: sourceSHA,
		Role: "text", Format: "pdf", Layout: true, BBox: true,
	}
}
