// Package cos connects the production asset store to a private, versioned Tencent COS bucket.
package cos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	cossdk "github.com/tencentyun/cos-go-sdk-v5"
)

// Storage handles signed PUTs and version-specific reads.
type Storage struct{ client *cossdk.Client }

// NewStorage connects an HTTPS bucket endpoint to credentials supplied by the deployment.
func NewStorage(bucketURL, secretID, secretKey, sessionToken string) (*Storage, error) {
	bucket, err := url.Parse(bucketURL)
	if err != nil || bucket.Scheme != "https" || bucket.Host == "" || bucket.User != nil || bucket.RawQuery != "" || bucket.Fragment != "" || (bucket.Path != "" && bucket.Path != "/") || secretID == "" || secretKey == "" {
		return nil, errors.New("private COS bucket URL and credentials required")
	}
	client := &http.Client{Timeout: 45 * time.Second, Transport: &cossdk.AuthorizationTransport{SecretID: secretID, SecretKey: secretKey, SessionToken: sessionToken}}
	return &Storage{client: cossdk.NewClient(&cossdk.BaseURL{BucketURL: bucket}, client)}, nil
}

// PresignUpload includes size and media type in the COS signature. Browsers set
// Content-Length from the File body, so it is excluded from script-supplied headers.
func (s *Storage) PresignUpload(ctx context.Context, upload domain.AssetUpload) (string, map[string]string, error) {
	headers := http.Header{}
	headers.Set("Content-Type", upload.ContentType)
	headers.Set("Content-Length", strconv.FormatInt(upload.Size, 10))
	headers.Set("x-cos-acl", "private")
	u, err := s.client.Object.GetPresignedURL2(ctx, http.MethodPut, upload.ObjectKey, time.Until(upload.ExpiresAt), &cossdk.PresignedURLOptions{Header: &headers})
	if err != nil {
		return "", nil, err
	}
	return u.String(), map[string]string{"Content-Type": upload.ContentType, "x-cos-acl": "private"}, nil
}

// Open reads the version ID from the same GET response as the immutable bytes.
func (s *Storage) Open(ctx context.Context, key, version string) (application.StoredAsset, error) {
	var ids []string
	if version != "" {
		ids = []string{version}
	}
	resp, err := s.client.Object.Get(ctx, key, nil, ids...)
	if err != nil {
		if cossdk.IsNotFoundError(err) {
			return application.StoredAsset{}, application.ErrAssetObject
		}
		return application.StoredAsset{}, err
	}
	return application.StoredAsset{Version: resp.Header.Get("x-cos-version-id"), ContentType: resp.Header.Get("Content-Type"), Size: resp.ContentLength, Body: resp.Body}, nil
}

// SaveArtifact uploads a private MP4 into the same versioned bucket.
func (s *Storage) SaveArtifact(ctx context.Context, key string, body io.Reader, size int64) (string, error) {
	opts := &cossdk.ObjectPutOptions{ObjectPutHeaderOptions: &cossdk.ObjectPutHeaderOptions{ContentType: "video/mp4", ContentLength: size}, ACLHeaderOptions: &cossdk.ACLHeaderOptions{XCosACL: "private"}}
	resp, err := s.client.Object.Put(ctx, key, body, opts)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	version := resp.Header.Get("x-cos-version-id")
	if version == "" || version == "null" {
		return "", application.ErrAssetObject
	}
	return version, nil
}

// OpenRange accepts only the exact partial representation from the pinned version.
func (s *Storage) OpenRange(ctx context.Context, ref domain.AssetObject, span application.ByteRange) (application.StoredAsset, error) {
	opt := &cossdk.ObjectGetOptions{Range: fmt.Sprintf("bytes=%d-%d", span.First, span.Last)}
	resp, err := s.client.Object.Get(ctx, ref.Key, opt, ref.Version)
	if err != nil {
		if cossdk.IsNotFoundError(err) {
			return application.StoredAsset{}, application.ErrAssetObject
		}
		return application.StoredAsset{}, err
	}
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != span.ContentRange(ref.Size) {
		resp.Body.Close()
		return application.StoredAsset{}, application.ErrAssetObject
	}
	return application.StoredAsset{Version: resp.Header.Get("x-cos-version-id"), ContentType: resp.Header.Get("Content-Type"), Size: resp.ContentLength, Body: resp.Body}, nil
}
