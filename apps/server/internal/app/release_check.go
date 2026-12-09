package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"

	"danny.vn/trachuan/apps/server/internal/releasecheck"
	"danny.vn/trachuan/apps/server/migrations"
	"danny.vn/trachuan/internal/embedding"
)

func runReleaseCheck(ctx context.Context, args []string, stdout io.Writer) error {
	return releaseCheck(ctx, args, os.Stdin, stdout)
}

func releaseCheck(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	rest, supported, queryStdin, err := releaseCheckModes(args)
	if err != nil {
		return err
	}
	kind, database, expected, err := releaseCheckArguments(rest)
	if err != nil {
		return err
	}
	if (supported && kind != "") || (queryStdin && database != "") {
		return errors.New("invalid release-check arguments")
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	base := os.Getenv("SERVER_QUERY_EMBEDDER_URL")
	if base == "" {
		base = "http://127.0.0.1:8091"
	}
	client := embedding.NewClient(base, &http.Client{Timeout: 10 * time.Second})
	if kind == "frameworks" {
		var report any
		if database == "" {
			report, err = releasecheck.DescribeFrameworks(ctx, client)
		} else {
			report, err = releasecheck.CheckFrameworks(ctx, os.Getenv("SERVER_CORPUS_DATABASE_URL"), database, client)
		}
		if err != nil {
			return err
		}
		if err = json.NewEncoder(stdout).Encode(report); err != nil {
			return fmt.Errorf("write frameworks report: %w", err)
		}
		return nil
	}
	if supported {
		return writeSupportedReport(ctx, client, database, expected, queryStdin, stdin, stdout)
	}
	report, err := releasecheck.Describe(ctx, client)
	if err != nil {
		return fmt.Errorf("describe release compatibility: %w", err)
	}
	if database != "" {
		report.ChangesProjection, err = releasecheck.Check(ctx, os.Getenv("SERVER_CORPUS_DATABASE_URL"), database, client, expected)
		if err != nil {
			return fmt.Errorf("check corpus release: %w", err)
		}
	}
	if err := json.NewEncoder(stdout).Encode(report); err != nil {
		return fmt.Errorf("write compatibility report: %w", err)
	}
	return nil
}

func writeSupportedReport(ctx context.Context, client *embedding.Client, database string, expected *releasecheck.ProjectionExpected, queryStdin bool, stdin io.Reader, stdout io.Writer) error {
	var report releasecheck.SupportedReport
	var err error
	if queryStdin {
		var version int64
		if version, err = migrations.LatestVersion(); err != nil {
			return err
		}
		report, err = releasecheck.DescribeSupportedQuery(ctx, stdin, version)
	} else {
		report, err = releasecheck.DescribeSupported(ctx, client)
	}
	if err != nil {
		return fmt.Errorf("describe supported recipes: %w", err)
	}
	if database != "" {
		report.ChangesProjection, err = releasecheck.CheckSupported(ctx, os.Getenv("SERVER_CORPUS_DATABASE_URL"), database, client, expected)
		if err != nil {
			return fmt.Errorf("check corpus release: %w", err)
		}
	}
	if err = json.NewEncoder(stdout).Encode(report); err != nil {
		return fmt.Errorf("write supported recipes report: %w", err)
	}
	return nil
}

func releaseCheckModes(args []string) ([]string, bool, bool, error) {
	modes := map[string]bool{}
	var rest []string
	for len(args) > 0 {
		switch args[0] {
		case "--supported-recipes", "--query-recipe-stdin":
			if modes[args[0]] {
				return nil, false, false, errors.New("invalid release-check arguments")
			}
			modes[args[0]] = true
			args = args[1:]
		default:
			n := min(2, len(args))
			rest, args = append(rest, args[:n]...), args[n:]
		}
	}
	if modes["--query-recipe-stdin"] && !modes["--supported-recipes"] {
		return nil, false, false, errors.New("invalid release-check arguments")
	}
	return rest, modes["--supported-recipes"], modes["--query-recipe-stdin"], nil
}

func releaseCheckArguments(args []string) (string, string, *releasecheck.ProjectionExpected, error) {
	values := map[string]string{}
	invalid := func() (string, string, *releasecheck.ProjectionExpected, error) {
		return "", "", nil, errors.New("invalid release-check arguments")
	}
	for len(args) > 0 {
		if len(args) < 2 {
			return invalid()
		}
		if _, ok := values[args[0]]; ok {
			return invalid()
		}
		switch args[0] {
		case "--kind", "--database", "--projection-version", "--projection-sha256", "--projection-release", "--projection-previous":
			values[args[0]] = args[1]
		default:
			return invalid()
		}
		args = args[2:]
	}
	kind, database := values["--kind"], values["--database"]
	if _, ok := values["--kind"]; ok && kind != "frameworks" {
		return invalid()
	}
	if _, ok := values["--database"]; ok && ((kind == "" && !releasecheck.ValidDatabase(database)) || (kind == "frameworks" && !releasecheck.ValidFrameworksDatabase(database))) {
		return invalid()
	}
	flags := []string{"--projection-version", "--projection-sha256", "--projection-release", "--projection-previous"}
	count := 0
	for _, flag := range flags {
		if _, ok := values[flag]; ok {
			count++
		}
	}
	if count == 0 {
		return kind, database, nil, nil
	}
	if count != len(flags) || database == "" || kind != "" {
		return invalid()
	}
	version, err := strconv.Atoi(values[flags[0]])
	if err != nil || version < 1 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(values[flags[1]]) || !releasecheck.ValidDatabase("corpus_vn_"+values[flags[2]]) || (values[flags[3]] != "" && !releasecheck.ValidDatabase("corpus_vn_"+values[flags[3]])) {
		return invalid()
	}
	return kind, database, &releasecheck.ProjectionExpected{Version: version, SHA256: values[flags[1]], Release: values[flags[2]], Previous: values[flags[3]]}, nil
}
