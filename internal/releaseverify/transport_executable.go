package releaseverify

func CheckTransportExecutable(path string) error {
	f, err := openExecutable(path)
	if err != nil {
		return err
	}
	return f.Close()
}
