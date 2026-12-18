package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
)

func decodeActivation(data []byte, digest string) (openAIActivation, error) {
	var activation openAIActivation
	if !validHex(digest, 64) || hashLine(data) != digest || json.Unmarshal(data, &activation) != nil {
		return activation, errors.New("invalid OpenAI activation")
	}
	canonical, actual, err := encodeOpenAIActivation(activation)
	if err != nil || actual != digest || !bytes.Equal(canonical, data) {
		return openAIActivation{}, errors.New("invalid OpenAI activation")
	}
	return activation, nil
}

func sealActivation(source, output *os.File, record ledgerRecord, refs map[string]fileReference) error {
	parent, err := sealDirectory(source, "activation", false)
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	if !validHex(record.ActivationSHA256, 64) {
		return errors.New("invalid OpenAI activation digest")
	}
	name := record.ActivationSHA256 + ".json"
	data, err := readPrivateAt(parent, name, maxActivationBytes)
	if err != nil {
		return err
	}
	activation, err := decodeActivation(data, record.ActivationSHA256)
	if err != nil {
		return err
	}
	if _, _, err = openAIPinnedAdmission(activation, record.ImageCount, record.VisionTextBytes); err != nil {
		return err
	}
	path := "ocr/activation/" + name
	if _, ok := refs[path]; ok {
		return nil
	}
	target, err := sealDirectory(output, "activation", true)
	if err != nil {
		return err
	}
	defer func() { _ = target.Close() }()
	if err = sealWrite(target, name, bytes.NewReader(data)); err != nil {
		return err
	}
	refs[path] = fileReference{SHA256: hashLine(data), Size: int64(len(data))}
	return nil
}
