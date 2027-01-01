// Package blob stores finished prints.
package blob

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// ErrMissing means there is no such file.
var ErrMissing = errors.New("file does not exist")

// Bucket keeps files.
type Bucket interface {
	Put(ctx context.Context, key, contentType string, body []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
}

// S3 is the real bucket.
type S3 struct {
	client *s3.Client
	sts    *sts.Client
	prefix string
	mu     sync.Mutex
	name   string
}

// NewS3 uses the bucket named prefix plus the AWS account ID.
func NewS3(cfg aws.Config, prefix string) *S3 {
	client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = cfg.BaseEndpoint != nil })
	return &S3{client: client, sts: sts.NewFromConfig(cfg), prefix: prefix}
}

func (b *S3) bucket(ctx context.Context) (*string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.name == "" {
		who, err := b.sts.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
		if err != nil {
			return nil, err
		}
		b.name = b.prefix + *who.Account
	}
	return aws.String(b.name), nil
}

func (b *S3) Put(ctx context.Context, key, contentType string, body []byte) error {
	bucket, err := b.bucket(ctx)
	if err != nil {
		return err
	}
	_, err = b.client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: &key, Body: bytes.NewReader(body), ContentType: &contentType})
	return err
}

func (b *S3) Get(ctx context.Context, key string) ([]byte, error) {
	bucket, err := b.bucket(ctx)
	if err != nil {
		return nil, err
	}
	found, err := b.client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: &key})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, ErrMissing
		}
		return nil, err
	}
	defer found.Body.Close()
	return io.ReadAll(found.Body)
}

// Memory is for running without AWS.
type Memory struct{ files sync.Map }

func (b *Memory) Put(_ context.Context, key, _ string, body []byte) error {
	b.files.Store(key, body)
	return nil
}

func (b *Memory) Get(_ context.Context, key string) ([]byte, error) {
	if body, ok := b.files.Load(key); ok {
		return body.([]byte), nil
	}
	return nil, ErrMissing
}
