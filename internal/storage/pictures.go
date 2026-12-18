package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"nep-server/internal/config"
	"nep-server/pkg/core"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

const (
	Avatars   = "avatars"
	GemImages = "gem-images"
)

type Pictures struct {
	client *s3.Client
	bucket string
}

func NewPictures(cfg config.AvatarS3, bucket string) *Pictures {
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
	return &Pictures{client: client, bucket: bucket}
}

func (s *Pictures) Put(ctx context.Context, key, contentType string, image []byte) error {
	cache := "private, no-store"
	if s.bucket == Avatars {
		cache = "public, max-age=300"
	}
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
		Body: bytes.NewReader(image), ContentLength: aws.Int64(int64(len(image))),
		ContentType: aws.String(contentType), CacheControl: aws.String(cache),
	})
	return err
}

func (s *Pictures) Get(ctx context.Context, key string) ([]byte, error) {
	obj, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, err
	}
	defer obj.Body.Close()
	data, err := io.ReadAll(io.LimitReader(obj.Body, core.MaxPictureBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > core.MaxPictureBytes {
		return nil, errors.New("invalid stored picture size")
	}
	return data, nil
}

func (s *Pictures) Remove(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	return err
}
