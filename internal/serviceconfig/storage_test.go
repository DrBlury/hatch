package serviceconfig

import (
	"strings"
	"testing"
)

func TestStorageDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		kind       Defaults
		input, key string
	}{
		{Defaults{DB: "postgres"}, "DATABASE_URL=postgres://alice:secret@db/", "DATABASE_URL"},
		{Defaults{DB: "mysql"}, "DATABASE_URL=mysql://alice:secret@db/hatch", "DATABASE_URL"},
		{Defaults{DB: "mariadb"}, "DATABASE_URL=mysql://alice:secret@db:3306/hatch?allowAllFiles=true", "DATABASE_URL"},
		{Defaults{DB: "cockroachdb"}, "DATABASE_URL=http://alice:secret@db/defaultdb", "DATABASE_URL"},
		{Defaults{DB: "sqlite"}, "DATABASE_URL=file:secret", "DATABASE_URL"},
		{Defaults{DB: "mongodb", Database: true}, "MONGO_URL=", "MONGO_URL"},
		{Defaults{DB: "sqlite", KV: "bbolt"}, "DATABASE_URL=records.db\nKV_URL=./records.db", "KV_URL"},
		{Defaults{DB: "sqlite", Transport: "sqlite"}, "DATABASE_URL=local.db\nSQLITE_FILE=local.db", "SQLITE_FILE"},
		{Defaults{Transport: "io", KV: "bbolt"}, "IO_FILE=keys\nKV_URL=keys", "KV_URL"},
		{Defaults{KV: "nats"}, "KV_URL=tcp://user:secret@broker:4222", "KV_URL"},
		{Defaults{KV: "memcached"}, "KV_URL=localhost:secret", "KV_URL"},
		{Defaults{KV: "valkey"}, "KV_URL=redis://user:secret@local:99999", "KV_URL"},
		{Defaults{KV: "redis"}, "KV_URL=http://user:secret@remote", "KV_URL"},
		{Defaults{KV: "redis"}, "KV_URL=redis://user:secret@remote/not-an-integer", "KV_URL"},
		{Defaults{S3: true}, "S3_ENDPOINT=s3://fake\nS3_SECRET_KEY=secret", "S3_ENDPOINT"},
		{Defaults{Mail: true}, "SMTP_ADDRESS=secret", "SMTP_ADDRESS"},
	} {
		_, err := Load(envFile(t, tc.input), tc.kind, false)
		if err == nil || !strings.Contains(err.Error(), tc.key) || strings.Contains(err.Error(), "secret") {
			t.Errorf("expected a safe %s diagnostic: %v", tc.key, err)
		}
	}
}
