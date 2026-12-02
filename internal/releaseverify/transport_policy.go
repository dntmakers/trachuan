package releaseverify

type PolicyLocations struct {
	Repository           string
	FrameworksRepository string
	Bucket               string
	Namespace            string
	Region               string
}

func TransportPolicy() (PolicyLocations, error) {
	p, err := parsePolicy(embeddedPolicy)
	if err != nil {
		return PolicyLocations{}, err
	}
	return PolicyLocations{Repository: p.corpusRepository, FrameworksRepository: p.frameworksRepository, Bucket: p.releaseBucket, Namespace: p.releaseNamespace, Region: p.region}, nil
}
