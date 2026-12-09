package releasefetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func Fetch(ctx context.Context, req Request) error {
	policy, err := releaseverify.TransportPolicy()
	if err != nil {
		return err
	}
	endpoint := ""
	if req.Country != "frameworks" {
		endpoint, err = policyEndpoint(policy.Namespace, policy.Region, os.Getenv("OCI_S3_ENDPOINT"))
		if err != nil {
			return err
		}
	}
	oras, common, err := orasTransport()
	if err != nil {
		return err
	}
	repository := policy.Repository
	if req.Country == "frameworks" {
		repository = policy.FrameworksRepository
		if repository == "" {
			return errors.New("frameworks policy unavailable")
		}
	}
	reg := registry{oras: oras, repository: repository}
	ops := operations{refresh: releaseverify.Refresh, artifact: func(ctx context.Context, country, rel string) ([]byte, []byte, error) {
		return reg.fetch(ctx, country+"-"+rel)
	}, verify: func(ctx context.Context, country, rel string, manifest, bundle []byte) (*releaseverify.Result, error) {
		kind := releaseverify.Law
		if country == "frameworks" {
			kind = releaseverify.Frameworks
			country = ""
		}
		return releaseverify.Verify(ctx, kind, country, rel, manifest, bundle)
	}, space: checkSpace}
	ops.download = func(ctx context.Context, d dumpMetadata, out io.Writer, stage *staging) error {
		config, err := stage.awsConfig(policy.Region)
		if err != nil {
			return err
		}
		env := append(append([]string{}, common...), "AWS_CONFIG_FILE="+config, "AWS_PROFILE=trachuan-release-upload", "AWS_EC2_METADATA_DISABLED=true", "AWS_CLI_AUTO_PROMPT=off", "AWS_PAGER=", "AWS_REQUEST_CHECKSUM_CALCULATION=when_required")
		aws := transport{path: os.Getenv("CORPUS_AWS"), kind: "aws", env: env, check: releaseverify.CheckTransportExecutable, run: runCommand}
		client := objectClient{aws: aws, bucket: policy.Bucket, endpoint: endpoint, get: runGet}
		if err = client.fetch(ctx, d.Object, d.Size, d.SHA256, out); err != nil {
			return err
		}
		return stage.removeAWSConfig()
	}
	return fetch(ctx, req, ops)
}
func FetchImage(ctx context.Context, req Request) error {
	repository, err := releaseverify.ImageRepository()
	if err != nil {
		return err
	}
	oras, _, err := orasTransport()
	if err != nil {
		return err
	}
	reg := registry{oras: oras, repository: repository}
	return fetchImage(ctx, req, imageOperations{refresh: releaseverify.Refresh, artifact: reg.fetchImage, verify: releaseverify.VerifyImage})
}
func orasTransport() (transport, []string, error) {
	account, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || account.HomeDir == "" {
		return transport{}, nil, errors.New("cannot locate account home")
	}
	common := []string{"HOME=" + account.HomeDir, "PATH=/usr/bin:/bin"}
	return transport{path: os.Getenv("CORPUS_ORAS"), kind: "oras", env: common, check: releaseverify.CheckTransportExecutable, run: runCommand}, common, nil
}
func policyEndpoint(namespace, region, configured string) (string, error) {
	endpoint := fmt.Sprintf("https://%s.compat.objectstorage.%s.oraclecloud.com", namespace, region)
	if configured != "" && configured != endpoint {
		return "", errors.New("OCI S3 endpoint differs from embedded policy")
	}
	return endpoint, nil
}
func checkSpace(parent *os.File, size int64) error {
	var st unix.Statfs_t
	if err := unix.Fstatfs(int(parent.Fd()), &st); err != nil || st.Bsize == 0 {
		return errors.New("cannot check free space")
	}
	needed := uint64(size) + 2*1024*1024*1024
	block := uint64(st.Bsize)
	if uint64(st.Bavail) < (needed+block-1)/block {
		return errors.New("insufficient free space")
	}
	return nil
}
