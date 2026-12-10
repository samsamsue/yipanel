package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLocalDriverAndPrune(t *testing.T) {
	dir := t.TempDir()
	drv, err := NewDriver(ProviderLocal, Config{BasePath: dir})
	if err != nil {
		t.Fatalf("NewDriver local: %v", err)
	}
	ctx := context.Background()
	if err := drv.Test(ctx); err != nil {
		t.Fatalf("Test: %v", err)
	}

	// Reject traversal
	if err := drv.Upload(ctx, "../escape.txt", strings.NewReader("nope"), 4); err == nil {
		t.Fatal("expected traversal error")
	}

	// Upload 4 backups with staggered timestamps
	for i := 1; i <= 4; i++ {
		name := fmt.Sprintf("db/app/app-mysql-2026010%d-030000.sql.gz", i)
		payload := fmt.Sprintf("dump-%d", i)
		if err := drv.Upload(ctx, name, strings.NewReader(payload), int64(len(payload))); err != nil {
			t.Fatalf("Upload %s: %v", name, err)
		}
		p := filepath.Join(dir, filepath.FromSlash(name))
		tm := time.Now().Add(time.Duration(i) * time.Minute)
		_ = os.Chtimes(p, tm, tm)
	}

	// Download & verify content
	rc, sz, err := drv.Download(ctx, "db/app/app-mysql-20260104-030000.sql.gz")
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(data) != "dump-4" || sz != 6 {
		t.Fatalf("unexpected download: %q (sz=%d)", string(data), sz)
	}

	// Prune keeping newest 2
	deleted, err := PruneRemote(ctx, drv, "db/app", "app-mysql-", 2)
	if err != nil {
		t.Fatalf("PruneRemote: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 deleted, got %d", deleted)
	}
	items, err := drv.List(ctx, "db/app")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 remaining, got %d", len(items))
	}
}

func TestS3DriverSigV4Flow(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	var lastAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		lastAuth = r.Header.Get("Authorization")
		if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 Credential=AKID123/") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<Error><Code>InvalidAccessKeyId</Code><Message>bad key</Message></Error>`))
			return
		}
		if r.Header.Get("x-amz-date") == "" || r.Header.Get("x-amz-content-sha256") == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		// Path style: /mybucket/...
		key := strings.TrimPrefix(r.URL.Path, "/mybucket/")
		key = strings.TrimLeft(key, "/")

		switch r.Method {
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				pref := r.URL.Query().Get("prefix")
				var buf bytes.Buffer
				buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult>`)
				for k, v := range objects {
					if pref != "" && !strings.HasPrefix(k, pref) {
						continue
					}
					fmt.Fprintf(&buf, `<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-12-10T03:00:00Z</LastModified></Contents>`, k, len(v))
				}
				buf.WriteString(`</ListBucketResult>`)
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write(buf.Bytes())
				return
			}
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			objects[key] = body
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	drv, err := NewDriver(ProviderS3, Config{
		Endpoint:  srv.URL,
		Region:    "auto",
		Bucket:    "mybucket",
		AccessKey: "AKID123",
		SecretKey: "SECRET456",
		BasePath:  "ypanel",
		PathStyle: true,
	})
	if err != nil {
		t.Fatalf("NewDriver s3: %v", err)
	}
	ctx := context.Background()
	if err := drv.Test(ctx); err != nil {
		t.Fatalf("S3 Test: %v", err)
	}
	payload := []byte("hello-s3-backup")
	if err := drv.Upload(ctx, "db/demo/backup.sql.gz", bytes.NewReader(payload), int64(len(payload))); err != nil {
		t.Fatalf("S3 Upload: %v", err)
	}
	items, err := drv.List(ctx, "db/demo")
	if err != nil {
		t.Fatalf("S3 List: %v", err)
	}
	if len(items) != 1 || items[0].Key != "db/demo/backup.sql.gz" || items[0].Size != int64(len(payload)) {
		t.Fatalf("unexpected S3 List result: %+v", items)
	}
	rc, _, err := drv.Download(ctx, "db/demo/backup.sql.gz")
	if err != nil {
		t.Fatalf("S3 Download: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != string(payload) {
		t.Fatalf("unexpected S3 download: %q", string(got))
	}
	if err := drv.Delete(ctx, "db/demo/backup.sql.gz"); err != nil {
		t.Fatalf("S3 Delete: %v", err)
	}
	itemsAfter, _ := drv.List(ctx, "db/demo")
	if len(itemsAfter) != 0 {
		t.Fatalf("expected empty after delete, got %+v", itemsAfter)
	}
}

func TestWebDAVDriverFlow(t *testing.T) {
	var mu sync.Mutex
	files := map[string][]byte{}
	mkcols := []string{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "davuser" || p != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "MKCOL":
			mkcols = append(mkcols, r.URL.Path)
			w.WriteHeader(http.StatusCreated)
		case "PROPFIND":
			var buf bytes.Buffer
			buf.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
			fmt.Fprintf(&buf, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>`, r.URL.Path)
			if r.Header.Get("Depth") == "1" {
				for k, v := range files {
					if strings.HasPrefix(k, strings.TrimRight(r.URL.Path, "/")+"/") {
						fmt.Fprintf(&buf, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getcontentlength>%d</D:getcontentlength><D:getlastmodified>Thu, 10 Dec 2026 03:00:00 GMT</D:getlastmodified><D:resourcetype/></D:prop></D:propstat></D:response>`, k, len(v))
					}
				}
			}
			buf.WriteString(`</D:multistatus>`)
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write(buf.Bytes())
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			files[r.URL.Path] = body
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			data, ok := files[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(files, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	drv, err := NewDriver(ProviderWebDAV, Config{
		URL:      srv.URL + "/dav",
		Username: "davuser",
		Password: "davpass",
		BasePath: "backups",
	})
	if err != nil {
		t.Fatalf("NewDriver webdav: %v", err)
	}
	ctx := context.Background()
	if err := drv.Test(ctx); err != nil {
		t.Fatalf("WebDAV Test: %v", err)
	}
	if err := drv.Upload(ctx, "db/site1/dump.sql.gz", strings.NewReader("dav-data"), 8); err != nil {
		t.Fatalf("WebDAV Upload: %v", err)
	}
	if len(mkcols) == 0 {
		t.Fatal("expected MKCOL directory creation calls")
	}
	items, err := drv.List(ctx, "db/site1")
	if err != nil {
		t.Fatalf("WebDAV List: %v", err)
	}
	if len(items) != 1 || items[0].Name != "dump.sql.gz" || items[0].Size != 8 {
		t.Fatalf("unexpected WebDAV List: %+v", items)
	}
	rc, _, err := drv.Download(ctx, "db/site1/dump.sql.gz")
	if err != nil {
		t.Fatalf("WebDAV Download: %v", err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "dav-data" {
		t.Fatalf("unexpected WebDAV content: %q", string(got))
	}
	if err := drv.Delete(ctx, "db/site1/dump.sql.gz"); err != nil {
		t.Fatalf("WebDAV Delete: %v", err)
	}
}
