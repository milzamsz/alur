// Package storage keeps the objects behind attachments in an S3-compatible bucket (Cloudflare R2 in production).
// The bucket is private: nothing is ever served from it directly. A person is let in for a few minutes with a
// presigned URL, and only after the application has checked that they may see or add the attachment.
package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// ErrNotFound says the object is not in the bucket.
var ErrNotFound = errors.New("storage: object not found")

// Upload is what a client needs to put an object: the URL, the method and the headers it must send with it.
type Upload struct {
	URL     string            `json:"url"`
	Method  string            `json:"method"`
	Headers map[string]string `json:"headers"`
}

// Store is what the application needs from object storage.
type Store interface {
	// PresignPut returns a URL that accepts exactly one object of this type and size until it expires.
	PresignPut(ctx context.Context, key, contentType string, size int64, expires time.Duration) (Upload, error)
	// PresignGet returns a URL that downloads the object as an attachment under the given file name.
	PresignGet(ctx context.Context, key, filename string, expires time.Duration) (string, error)
	// Size is the size of the stored object, or ErrNotFound.
	Size(ctx context.Context, key string) (int64, error)
	// Delete removes the object. A missing object is not an error.
	Delete(ctx context.Context, key string) error
}

// Config says where the bucket is.
type Config struct {
	Endpoint        string // for R2: https://<account>.r2.cloudflarestorage.com
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Region          string // R2 uses "auto"
}

// Configured says whether enough is set to use the bucket.
func (c Config) Configured() bool {
	return c.Endpoint != "" && c.Bucket != "" && c.AccessKeyID != "" && c.SecretAccessKey != ""
}

// S3 is a Store over an S3-compatible API, addressed by path so that it works with R2 and with a local server.
type S3 struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// NewS3 builds the store. It does not contact the bucket.
func NewS3(c Config) (*S3, error) {
	if !c.Configured() {
		return nil, errors.New("storage: endpoint, bucket and keys are all needed")
	}
	if u, err := url.Parse(c.Endpoint); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("storage: %q is not an http or https endpoint", c.Endpoint)
	}
	region := c.Region
	if region == "" {
		region = "auto"
	}
	client := s3.New(s3.Options{
		Region:       region,
		BaseEndpoint: aws.String(c.Endpoint),
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey, ""),
		// R2 and most compatible servers do not take the SDK's default checksum headers on presigned uploads.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &S3{client: client, presign: s3.NewPresignClient(client), bucket: c.Bucket}, nil
}

func (s *S3) PresignPut(ctx context.Context, key, contentType string, size int64, expires time.Duration) (Upload, error) {
	r, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), ContentType: aws.String(contentType), ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return Upload{}, err
	}
	h := map[string]string{}
	for k, v := range r.SignedHeader {
		if len(v) > 0 && !isHopHeader(k) {
			h[k] = v[0]
		}
	}
	return Upload{URL: r.URL, Method: r.Method, Headers: h}, nil
}

// isHopHeader is a header a browser sets itself and refuses to be told.
func isHopHeader(k string) bool {
	switch http.CanonicalHeaderKey(k) {
	case "Host", "Content-Length":
		return true
	}
	return false
}

func (s *S3) PresignGet(ctx context.Context, key, filename string, expires time.Duration) (string, error) {
	r, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
		ResponseContentDisposition: aws.String(contentDisposition(filename)),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}

// contentDisposition makes a browser save the file instead of showing it, so an uploaded page or script never runs
// in the origin of the bucket.
func contentDisposition(filename string) string {
	return "attachment; filename*=UTF-8''" + url.PathEscape(filename)
}

func (s *S3) Size(ctx context.Context, key string) (int64, error) {
	r, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) && (ae.ErrorCode() == "NotFound" || ae.ErrorCode() == "NoSuchKey") {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return aws.ToInt64(r.ContentLength), nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	return err
}
