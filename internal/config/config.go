package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port                   string
	SupabaseURL            string
	SupabaseKey            string
	SupabasePublishableKey string
	InfluxURL              string
	InfluxToken            string
	InfluxOrg              string
	InfluxBucket           string
	Environment            string
	AvatarS3               AvatarS3
}

var publishableKey = regexp.MustCompile(`^sb_publishable_[A-Za-z0-9_-]+$`)

type AvatarS3 struct {
	Endpoint        string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
}

func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load .env: %w", err)
	}
	cfg := Config{
		Port: os.Getenv("PORT"), SupabaseURL: strings.TrimRight(os.Getenv("SUPABASE_URL"), "/"),
		SupabaseKey:            os.Getenv("SUPABASE_KEY"),
		SupabasePublishableKey: os.Getenv("SUPABASE_PUBLISHABLE_KEY"),
		InfluxURL:              os.Getenv("INFLUX_URL"), InfluxToken: os.Getenv("INFLUX_TOKEN"),
		InfluxOrg: os.Getenv("INFLUX_ORG"), InfluxBucket: os.Getenv("INFLUX_BUCKET"),
		Environment: os.Getenv("APP_ENV"),
		AvatarS3: AvatarS3{
			Endpoint: os.Getenv("AVATAR_S3_ENDPOINT"), Region: os.Getenv("AVATAR_S3_REGION"),
			AccessKeyID: os.Getenv("AVATAR_S3_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("AVATAR_S3_SECRET_ACCESS_KEY"),
		},
	}
	if cfg.Port == "" {
		cfg.Port = "8080"
	}
	if port, err := strconv.Atoi(cfg.Port); err != nil || port < 1 || port > 65535 {
		return cfg, errors.New("PORT must be between 1 and 65535")
	}
	if cfg.SupabaseKey == "" || !validURL(cfg.SupabaseURL) {
		return cfg, errors.New("SUPABASE_URL and a server-only SUPABASE_KEY are required")
	}
	if cfg.SupabasePublishableKey != "" && !publishableKey.MatchString(cfg.SupabasePublishableKey) {
		return cfg, errors.New("SUPABASE_PUBLISHABLE_KEY must be a publishable key (sb_publishable_...)")
	}
	if cfg.Environment == "" {
		cfg.Environment = "qa"
	}
	if cfg.Environment != "qa" && cfg.Environment != "pilot" {
		return cfg, errors.New("APP_ENV must be qa or pilot")
	}
	if s3 := cfg.AvatarS3; s3 != (AvatarS3{}) &&
		(!validURL(s3.Endpoint) || s3.Region == "" || s3.AccessKeyID == "" || s3.SecretAccessKey == "") {
		return cfg, errors.New("set AVATAR_S3_ENDPOINT, AVATAR_S3_REGION, AVATAR_S3_ACCESS_KEY_ID and AVATAR_S3_SECRET_ACCESS_KEY together")
	}
	if cfg.InfluxURL != "" || cfg.InfluxToken != "" || cfg.InfluxOrg != "" ||
		cfg.InfluxBucket != "" {
		if !validURL(cfg.InfluxURL) || cfg.InfluxToken == "" || cfg.InfluxOrg == "" ||
			cfg.InfluxBucket == "" {
			return cfg, errors.New(
				"set INFLUX_URL, INFLUX_TOKEN, INFLUX_ORG and INFLUX_BUCKET together",
			)
		}
	}
	return cfg, nil
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" &&
		(u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")))
}
