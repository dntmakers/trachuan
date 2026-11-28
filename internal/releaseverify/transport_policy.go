package releaseverify

type PolicyLocations struct {
	Repository string
	Bucket     string
	Namespace  string
	Region     string
}

func TransportPolicy() (PolicyLocations, error) {
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return PolicyLocations{}, err
	}
	return PolicyLocations{Repository: p.corpusRepository, Bucket: p.releaseBucket, Namespace: p.releaseNamespace, Region: p.region}, nil
}
