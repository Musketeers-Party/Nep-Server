package users

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"nep-server/internal/config"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const avatarBucket = "avatars"

type avatarStore struct {
	client *s3.Client
}

func newAvatarStore(cfg config.AvatarS3) *avatarStore {
	if cfg.Endpoint == "" {
		return nil
	}
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(strings.TrimRight(cfg.Endpoint, "/")),
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		UsePathStyle: true,
		HTTPClient: &http.Client{
			Timeout:       6 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	return &avatarStore{client: client}
}

func (s *avatarStore) put(ctx context.Context, key, contentType string, image []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(avatarBucket), Key: aws.String(key),
		Body: bytes.NewReader(image), ContentLength: aws.Int64(int64(len(image))),
		ContentType: aws.String(contentType), CacheControl: aws.String("public, max-age=300"),
	})
	return err
}

func (s *avatarStore) remove(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(avatarBucket), Key: aws.String(key),
	})
	return err
}
