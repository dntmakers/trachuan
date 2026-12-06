package stage

func ComponentPresentInputHash(bodyInput, registryHash string) string {
	return RecipeHash("extract-components-input", "1", bodyInput, registryHash)
}

func ComponentInactiveInputHash(key, membershipHash, fetchHash, registryHash string) string {
	return RecipeHash("extract-components-inactive-input", "1", key, membershipHash, fetchHash, registryHash)
}

func ComponentAbsentInputHash(key, registryHash string) string {
	return RecipeHash("extract-components-absent-input", "1", key, registryHash)
}
