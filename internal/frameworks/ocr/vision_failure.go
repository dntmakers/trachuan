package ocr

type visionFailure struct{ kind string }

func (e visionFailure) Error() string { return "Vision response rejected" }
