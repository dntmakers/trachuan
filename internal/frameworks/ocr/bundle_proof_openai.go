package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
)

func proofOpenAIDebit(vision bundleContents, visionPath string, sealed *sealedFileReader, key checkerKey, record ledgerRecord) error {
	root := filepath.Dir(filepath.Dir(filepath.Dir(visionPath)))
	var activation openAIActivation
	var err error
	if sealed == nil {
		activation, err = readOpenAIActivation(root, record.ActivationSHA256)
	} else {
		var data []byte
		data, err = sealed.read("ocr/activation/"+record.ActivationSHA256+".json", 1024*1024)
		if err == nil {
			if json.Unmarshal(data, &activation) != nil {
				return errors.New("invalid OpenAI activation")
			}
			canonical, digest, encodeErr := encodeOpenAIActivation(activation)
			if encodeErr != nil || digest != record.ActivationSHA256 || !bytes.Equal(data, canonical) {
				return errors.New("invalid OpenAI activation")
			}
		}
	}
	if err != nil {
		return err
	}
	imagesPath := filepath.Join(visionPath, "images")
	dir, err := releaseverify.OpenPrivateDirectory(imagesPath)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	pages := make([]Page, len(vision.Pages))
	for i, row := range vision.Pages {
		pages[i].Text = row.Text
		err = verifySourceMember(sealed, dir, imagesPath, strconv.Itoa(i+1)+".jpg", vision.Vision.Images[i], maxPageBytes, func(r io.Reader) error {
			var readErr error
			pages[i].Image, readErr = io.ReadAll(r)
			return readErr
		})
		if err != nil {
			return err
		}
	}
	expected, err := makeOpenAIDebitFromActivation(pages, key, record.ActivationSHA256, activation)
	if err != nil {
		return err
	}
	return matchOpenAIDebit(record, expected)
}
