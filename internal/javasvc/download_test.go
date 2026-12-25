package javasvc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"power-mine/internal/domain"
)

func testArchive(url, payload string) temurinPackage {
	return temurinPackage{Link: url, Name: "java.zip", Size: int64(len(payload)), Checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
}

func TestDownloadRestartedProcess(t *testing.T) {
	const payload = "0123456789"
	for _, test := range []struct {
		name, prefix, header, body string
		code                       int
		wantRestart                bool
	}{
		{"resume", "0123", "bytes 4-9/10", "456789", 206, false},
		{"range ignored", "0123", "", payload, 200, false},
		{"wrong start", "0123", "bytes 2-9/10", "23456789", 206, true},
		{"wrong total", "0123", "bytes 4-9/15", "456789", 206, true},
		{"range rejected", "0123", "bytes */10", "", 416, true},
		{"bad prefix", "abcd", "bytes 4-9/10", "456789", 206, true},
		{"oversized partial", payload + "!", "", payload, 200, false},
		{"complete but corrupt", "abcdefghij", "", payload, 200, false},
		{"complete pending rename", payload, "", "", 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "java.zip")
			if err := os.WriteFile(path+".part", []byte(test.prefix), 0600); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if test.code == 0 {
					t.Error("redownloaded a complete archive")
					return
				}
				want := ""
				if len(test.prefix) < len(payload) {
					want = fmt.Sprintf("bytes=%d-", len(test.prefix))
				}
				if r.Header.Get("Range") != want {
					t.Errorf("Range=%q, want %q", r.Header.Get("Range"), want)
				}
				w.Header().Set("Content-Range", test.header)
				w.WriteHeader(test.code)
				io.WriteString(w, test.body)
			}))
			defer server.Close()
			var events []domain.JavaInstallProgress
			err := NewService(dir).ensureArchive(context.Background(), path, testArchive(server.URL, payload), func(p domain.JavaInstallProgress) { events = append(events, p) })
			if test.wantRestart {
				if !errors.Is(err, errRestartDownload) {
					t.Fatalf("expected clean retry, got %v", err)
				}
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal("published bad archive")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if got, err := os.ReadFile(path); err != nil || string(got) != payload {
					t.Fatalf("got %q, err=%v", got, err)
				}
				if test.name == "resume" && (len(events) < 2 || events[0].Current != 4 || events[0].Total != 10 || !strings.Contains(events[0].Message, "Resuming") || events[len(events)-1].Current != 10) {
					t.Fatalf("incorrect resume progress: %+v", events)
				}
			}
			if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
				t.Fatal("partial file not cleaned up")
			}
		})
	}
}

func TestDownloadIdleTimeoutPreservesPartial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "012")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "java.zip")
	s := NewService(dir)
	s.idleTimeout = 250 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	err := s.ensureArchive(ctx, path, testArchive(server.URL, "012345"), func(domain.JavaInstallProgress) {})
	if !errors.Is(err, errDownloadIdle) {
		t.Fatalf("expected idle timeout, got %v", err)
	}
	if got, err := os.ReadFile(path + ".part"); err != nil || string(got) != "012" {
		t.Fatalf("partial data %q, err=%v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("published incomplete archive")
	}
}

func TestDownloadProgressResetsTimeoutEvenWithinOnePercent(t *testing.T) {
	payload := strings.Repeat("x", 8192)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 8; i++ {
			io.WriteString(w, payload[i:i+1])
			w.(http.Flusher).Flush()
			time.Sleep(75 * time.Millisecond)
		}
		io.WriteString(w, payload[8:])
	}))
	defer server.Close()
	dir := t.TempDir()
	s := NewService(dir)
	s.idleTimeout = 300 * time.Millisecond
	if err := s.ensureArchive(context.Background(), filepath.Join(dir, "java.zip"), testArchive(server.URL, payload), func(domain.JavaInstallProgress) {}); err != nil {
		t.Fatal(err)
	}
}

func TestCancelAndResumeDownload(t *testing.T) {
	const payload = "abcdefgh"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "":
			io.WriteString(w, payload[:3])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "bytes=3-":
			w.Header().Set("Content-Range", "bytes 3-7/8")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, payload[3:])
		default:
			t.Errorf("unexpected Range %q", r.Header.Get("Range"))
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "java.zip")
	asset := testArchive(server.URL, payload)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := NewService(dir).ensureArchive(ctx, path, asset, func(p domain.JavaInstallProgress) {
		if p.Current == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	if err := NewService(dir).ensureArchive(ctx2, path, asset, func(domain.JavaInstallProgress) {}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != payload {
		t.Fatalf("resumed data %q, err=%v", got, err)
	}
}

func TestParallelInstallCannotChangeSharedDownload(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "runtimes", "temurin-17")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, ".install.lock")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := lockInstall(f); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, err := NewService(dir).InstallTemurin(ctx, 17, nil); !errors.Is(err, errInstallBusy) {
		t.Fatalf("expected installation busy, got %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := os.OpenFile(name, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if err := lockInstall(next); err != nil {
		t.Fatalf("lock persisted after close: %v", err)
	}
}

func TestStalledDownloadRetriesFromLastByte(t *testing.T) {
	const payload = "temurin-archive"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Range") {
		case "":
			io.WriteString(w, payload[:7])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "bytes=7-":
			w.Header().Set("Content-Range", "bytes 7-14/15")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, payload[7:])
		default:
			t.Errorf("unexpected Range %q", r.Header.Get("Range"))
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	s := NewService(dir)
	s.idleTimeout = 300 * time.Millisecond
	path := filepath.Join(dir, "java.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	attempts := 0
	err := retryJavaRequest(ctx, func() error {
		attempts++
		return s.ensureArchive(ctx, path, testArchive(server.URL, payload), func(domain.JavaInstallProgress) {})
	})
	if err != nil || attempts != 2 {
		t.Fatalf("got %d attempts, error %v", attempts, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != payload {
		t.Fatalf("resumed archive = %q, err=%v", got, err)
	}
}
