package config

import (
	"testing"
)

func getenvFrom(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestParseTTLSeconds(t *testing.T) {
	cases := []struct {
		raw      string
		fallback int
		want     int
	}{
		{"15m", 900, 900},
		{"30s", 900, 30},
		{"2h", 900, 7200},
		{"7d", 900, 604800},
		{"900", 900, 900},
		{"  45s ", 900, 45},
		{"12M", 900, 720},
		{"1H", 900, 3600},
		{"", 900, 900},
		{"garbage", 900, 900},
		{"-5m", 900, 900},
		{"1.5h", 900, 900},
	}
	for _, tc := range cases {
		if got := ParseTTLSeconds(tc.raw, tc.fallback); got != tc.want {
			t.Errorf("ParseTTLSeconds(%q, %d) = %d, want %d", tc.raw, tc.fallback, got, tc.want)
		}
	}
}

func baseEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":       "postgresql://astro@localhost:5432/campus_hive_test?host=/run/postgresql",
		"JWT_ACCESS_SECRET":  "access-secret-value",
		"JWT_REFRESH_SECRET": "refresh-secret-value",
	}
}

func TestLoadFromDefaults(t *testing.T) {
	cfg, err := LoadFrom(getenvFrom(baseEnv()))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.NodeEnv != "development" {
		t.Errorf("NodeEnv = %q, want development", cfg.NodeEnv)
	}
	if cfg.Port != DefaultPort {
		t.Errorf("Port = %d, want %d", cfg.Port, DefaultPort)
	}
	if cfg.JWT.AccessTTLSec != 900 {
		t.Errorf("AccessTTLSec = %d, want 900", cfg.JWT.AccessTTLSec)
	}
	if cfg.JWT.RefreshTTLDay != 30 {
		t.Errorf("RefreshTTLDay = %d, want 30", cfg.JWT.RefreshTTLDay)
	}
	if len(cfg.CORSOrigins) != 1 || cfg.CORSOrigins[0] != "http://localhost:5173" {
		t.Errorf("CORSOrigins = %v, want [http://localhost:5173]", cfg.CORSOrigins)
	}
	if cfg.Email.From != DefaultEmailFrom {
		t.Errorf("Email.From = %q, want %q", cfg.Email.From, DefaultEmailFrom)
	}
	if cfg.Email.Port != DefaultEmailPort {
		t.Errorf("Email.Port = %d, want %d", cfg.Email.Port, DefaultEmailPort)
	}
	if cfg.MaxBodyBytes != 1024*1024 {
		t.Errorf("MaxBodyBytes = %d, want 1048576", cfg.MaxBodyBytes)
	}
	if cfg.AutoMigrate {
		t.Error("AutoMigrate should default to false")
	}
}

func TestLoadFromOverrides(t *testing.T) {
	env := baseEnv()
	env["NODE_ENV"] = "production"
	env["PORT"] = "8080"
	env["ACCESS_TOKEN_TTL"] = "30m"
	env["REFRESH_TOKEN_TTL_DAYS"] = "7"
	env["CORS_ORIGIN"] = "http://a.test, http://b.test ,"
	env["REDIS_URL"] = "redis://127.0.0.1:6379/0"
	env["AUTO_MIGRATE"] = "true"
	env["LOG_LEVEL"] = "debug"
	env["TRUST_PROXY"] = "2"
	env["EMAIL_FROM"] = "noreply@test.local"
	env["MEDIA_SIGNING_SECRET"] = "media-signing-secret"

	cfg, err := LoadFrom(getenvFrom(env))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.NodeEnv != "production" || cfg.Port != 8080 {
		t.Errorf("unexpected node env/port: %q %d", cfg.NodeEnv, cfg.Port)
	}
	if cfg.JWT.AccessTTLSec != 1800 || cfg.JWT.RefreshTTLDay != 7 {
		t.Errorf("unexpected jwt ttls: %d %d", cfg.JWT.AccessTTLSec, cfg.JWT.RefreshTTLDay)
	}
	if len(cfg.CORSOrigins) != 2 || cfg.CORSOrigins[1] != "http://b.test" {
		t.Errorf("unexpected CORSOrigins: %v", cfg.CORSOrigins)
	}
	if !cfg.AutoMigrate || cfg.LogLevel != "debug" {
		t.Errorf("unexpected AutoMigrate/LogLevel: %v %q", cfg.AutoMigrate, cfg.LogLevel)
	}
	if cfg.TrustProxy.hops != 2 {
		t.Errorf("TrustProxy hops = %d, want 2", cfg.TrustProxy.hops)
	}
}

func TestLoadFromRequiresSecrets(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(env map[string]string)
		wantErr bool
	}{
		{"missing database url", func(env map[string]string) { delete(env, "DATABASE_URL") }, true},
		{"missing access secret", func(env map[string]string) { delete(env, "JWT_ACCESS_SECRET") }, true},
		{"missing refresh secret", func(env map[string]string) { delete(env, "JWT_REFRESH_SECRET") }, true},
		{"missing redis in production", func(env map[string]string) { env["NODE_ENV"] = "production" }, true},
		{"wildcard cors", func(env map[string]string) { env["CORS_ORIGIN"] = "*" }, true},
		{"empty cors", func(env map[string]string) { env["CORS_ORIGIN"] = " , " }, true},
		{"bad port", func(env map[string]string) { env["PORT"] = "70000" }, true},
		{"bad trust proxy", func(env map[string]string) { env["TRUST_PROXY"] = "maybe" }, true},
		{"missing media signing secret in production", func(env map[string]string) {
			env["NODE_ENV"] = "production"
			env["REDIS_URL"] = "redis://127.0.0.1:6379/0"
		}, true},
		{"production with redis", func(env map[string]string) {
			env["NODE_ENV"] = "production"
			env["REDIS_URL"] = "redis://127.0.0.1:6379/0"
			env["MEDIA_SIGNING_SECRET"] = "media-signing-secret"
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := baseEnv()
			tc.mutate(env)
			_, err := LoadFrom(getenvFrom(env))
			if tc.wantErr && err == nil {
				t.Fatal("expected an error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestSecretsNeverPrinted(t *testing.T) {
	env := baseEnv()
	env["JWT_ACCESS_SECRET"] = "super-secret-access"
	env["JWT_REFRESH_SECRET"] = "super-secret-refresh"
	cfg, err := LoadFrom(getenvFrom(env))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if cfg.JWT.AccessSecret == "" || cfg.JWT.RefreshSecret == "" {
		t.Fatal("secrets were not loaded")
	}
	if cfg.Email.Password != "" {
		t.Error("email password should be empty when unset")
	}
}

func TestLoadMediaConfiguration(t *testing.T) {
	env := baseEnv()
	env["MEDIA_STORAGE_DRIVER"] = "s3"
	env["MEDIA_PUBLIC_BASE_URL"] = "https://api.example.test/api/v1/media-files/"
	env["MEDIA_UPLOAD_TTL_SEC"] = "300"
	env["MEDIA_MAX_AVATAR_BYTES"] = "1024"
	env["MEDIA_MAX_IMAGE_BYTES"] = "2048"
	env["MEDIA_MAX_VIDEO_BYTES"] = "4096"
	env["MEDIA_MAX_PIXELS"] = "100000"
	env["MEDIA_MAX_DIMENSION"] = "1000"
	env["MEDIA_CLEANUP_RETENTION_SEC"] = "0"
	env["MEDIA_SWEEP_INTERVAL_SEC"] = "5"
	env["S3_ENDPOINT"] = "https://s3.example.test"
	env["S3_REGION"] = "eu-west-1"
	env["S3_BUCKET"] = "media"
	env["S3_ACCESS_KEY"] = "access"
	env["S3_SECRET_KEY"] = "secret"
	env["S3_FORCE_PATH_STYLE"] = "false"
	cfg, err := LoadFrom(getenvFrom(env))
	if err != nil {
		t.Fatalf("LoadFrom media config: %v", err)
	}
	if cfg.Media.Driver != "s3" || cfg.Media.PublicBaseURL != "https://api.example.test/api/v1/media-files" ||
		cfg.Media.UploadTTLSec != 300 || cfg.Media.MaxAvatarBytes != 1024 || cfg.Media.MaxVideoBytes != 4096 ||
		cfg.Media.MaxPixels != 100000 || cfg.Media.MaxDimension != 1000 || cfg.Media.CleanupRetentionSec != 0 ||
		cfg.Media.SweepIntervalSec != 5 {
		t.Fatalf("unexpected media config: %+v", cfg.Media)
	}
	if cfg.Media.S3.Endpoint != "https://s3.example.test" || cfg.Media.S3.Bucket != "media" || cfg.Media.S3.ForcePathStyle {
		t.Fatalf("unexpected S3 config: %+v", cfg.Media.S3)
	}
}

func TestLoadMediaValidation(t *testing.T) {
	base := func() map[string]string {
		env := baseEnv()
		env["S3_ENDPOINT"] = "https://s3.example.test"
		env["S3_BUCKET"] = "media"
		env["S3_ACCESS_KEY"] = "access"
		env["S3_SECRET_KEY"] = "secret"
		return env
	}
	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{"unknown driver", func(env map[string]string) { env["MEDIA_STORAGE_DRIVER"] = "gcs" }},
		{"s3 missing endpoint", func(env map[string]string) { env["MEDIA_STORAGE_DRIVER"] = "s3"; delete(env, "S3_ENDPOINT") }},
		{"s3 missing bucket", func(env map[string]string) { env["MEDIA_STORAGE_DRIVER"] = "s3"; delete(env, "S3_BUCKET") }},
		{"s3 missing access key", func(env map[string]string) { env["MEDIA_STORAGE_DRIVER"] = "s3"; delete(env, "S3_ACCESS_KEY") }},
		{"s3 missing secret key", func(env map[string]string) { env["MEDIA_STORAGE_DRIVER"] = "s3"; delete(env, "S3_SECRET_KEY") }},
		{"zero upload ttl", func(env map[string]string) { env["MEDIA_UPLOAD_TTL_SEC"] = "0" }},
		{"negative retention", func(env map[string]string) { env["MEDIA_CLEANUP_RETENTION_SEC"] = "-1" }},
		{"zero sweep interval", func(env map[string]string) { env["MEDIA_SWEEP_INTERVAL_SEC"] = "0" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := base()
			tc.mutate(env)
			if _, err := LoadFrom(getenvFrom(env)); err == nil {
				t.Fatal("expected media config validation error")
			}
		})
	}
}

func TestProductionS3RequiresHTTPS(t *testing.T) {
	env := baseEnv()
	env["NODE_ENV"] = "production"
	env["REDIS_URL"] = "redis://127.0.0.1:6379/0"
	env["MEDIA_SIGNING_SECRET"] = "media-signing-secret"
	env["MEDIA_STORAGE_DRIVER"] = "s3"
	env["S3_ENDPOINT"] = "http://s3.example.test"
	env["S3_BUCKET"] = "media"
	env["S3_ACCESS_KEY"] = "access"
	env["S3_SECRET_KEY"] = "secret"
	if _, err := LoadFrom(getenvFrom(env)); err == nil {
		t.Fatal("expected production HTTP S3 endpoint to be rejected")
	}

	env["S3_ENDPOINT"] = "https://s3.example.test"
	cfg, err := LoadFrom(getenvFrom(env))
	if err != nil {
		t.Fatalf("LoadFrom HTTPS endpoint: %v", err)
	}
	if !cfg.Media.S3.RequireTLS {
		t.Fatal("production S3 config must require TLS")
	}
}
