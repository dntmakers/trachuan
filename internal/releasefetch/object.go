package releasefetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type objectClient struct {
	aws              transport
	bucket, endpoint string
	get              func(context.Context, transport, []string, io.Writer, int64, string) ([]byte, error)
}

func strongETag(value string) bool {
	if len(value) < 2 || len(value) > 1024 || value[0] != '"' || value[len(value)-1] != '"' {
		return false
	}
	for _, ch := range []byte(value[1 : len(value)-1]) {
		if ch != 0x21 && (ch < 0x23 || ch > 0x7e) && ch < 0x80 {
			return false
		}
	}
	return true
}

func parseHead(data []byte, size int64) (string, error) {
	var head struct {
		Size int64  `json:"ContentLength"`
		ETag string `json:"ETag"`
	}
	if len(data) > 1024*1024 || json.Unmarshal(data, &head) != nil || head.Size != size || !strongETag(head.ETag) {
		return "", errors.New("object HEAD mismatch")
	}
	return head.ETag, nil
}
func checkResponse(data []byte, size int64, etag string) error {
	var result struct {
		ETag  string `json:"ETag"`
		Range string `json:"ContentRange"`
	}
	if len(data) > 1024*1024 || json.Unmarshal(data, &result) != nil || result.ETag != etag || result.Range != fmt.Sprintf("bytes 0-%d/%d", size-1, size) {
		return errors.New("object response mismatch")
	}
	return nil
}
func (o objectClient) fetch(ctx context.Context, key string, size int64, digest string, out io.Writer) error {
	common := []string{"--endpoint-url", o.endpoint, "--no-cli-pager", "s3api"}
	headArgs := append(append([]string{}, common...), "head-object", "--bucket", o.bucket, "--key", key, "--output", "json")
	var head bytes.Buffer
	if err := o.aws.call(ctx, headArgs, &boundedWriter{out: &head, remaining: 1024 * 1024}); err != nil {
		return err
	}
	etag, err := parseHead(head.Bytes(), size)
	if err != nil {
		return err
	}
	args := append(append([]string{}, common...), "get-object", "--bucket", o.bucket, "--key", key, "--range", fmt.Sprintf("bytes=0-%d", size-1), "--if-match", etag, "--output", "json", "/dev/fd/3")
	result, err := o.get(ctx, o.aws, args, out, size, digest)
	if err != nil {
		return err
	}
	return checkResponse(result, size, etag)
}
