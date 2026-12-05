package openapiyaml

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/jsonschema-go/jsonschema"
)

func Command(args []string, schema *jsonschema.Schema) error {
	flags := flag.NewFlagSet("schema-gen", flag.ContinueOnError)
	checkOnly := flags.Bool("check", false, "fail on drift without writing")
	path := flags.String("file", "packages/schema/openapi.yaml", "OpenAPI document to update")
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments %q", flags.Args())
	}
	data, err := os.ReadFile(*path)
	if err != nil {
		return fmt.Errorf("read openapi document: %w", err)
	}
	if *checkOnly {
		return check(data, schema)
	}
	out, err := render(data, schema)
	if err != nil {
		return err
	}
	if bytes.Equal(out, data) {
		return nil
	}
	return replaceFile(*path, out)
}

func replaceFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("write openapi document: %w", err)
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("write openapi document: %w", err)
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = file.Sync()
	}
	err = errors.Join(err, file.Close())
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.Join(fmt.Errorf("write openapi document: %w", err), os.Remove(file.Name()))
	}
	return nil
}
