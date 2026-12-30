package sftpx_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kobri-sh/kobrish/pkg/sftpx"
	"github.com/kobri-sh/kobrish/pkg/sshx"
	"github.com/kobri-sh/kobrish/pkg/sshx/sshtest"
)

type anyKnown struct{}

func (anyKnown) Elsewhere(string, string) bool        { return false }
func (anyKnown) Lookup(string) (string, string, bool) { return "", "", false }
func (anyKnown) Pin(string, string, string, string)   {}

func connect(t *testing.T, root string) sftpx.Remote {
	t.Helper()
	cl, err := connectConn(t, root).SFTP()
	if err != nil {
		t.Fatal(err)
	}
	return sftpx.NewRemote(cl)
}

func connectConn(t *testing.T, root string) *sshx.Conn {
	t.Helper()
	s := sshtest.Start(t, root)
	c, err := sshx.Dial(context.Background(), sshx.Config{
		Addr: s.Addr, Port: s.Port, User: s.User, Password: s.Password,
		KnownHosts: anyKnown{}, ConfirmHostKey: func(sshx.HostKeyRequest) bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func write(t *testing.T, p string, data string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runJob(t *testing.T, q *sftpx.Queue, run sftpx.RunFunc) sftpx.JobView {
	t.Helper()
	var wg sync.WaitGroup
	wg.Add(1)
	var got sftpx.JobView
	q.OnFinish = func(v sftpx.JobView) { got = v; wg.Done() }
	q.Add("job", "host", "/x", false, run)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("job timed out")
	}
	return got
}

func TestListClassifyAndTreeCopy(t *testing.T) {
	remoteRoot := t.TempDir()
	write(t, filepath.Join(remoteRoot, "site/deploy.sh"), "#!/bin/sh\necho hi\n")
	write(t, filepath.Join(remoteRoot, "site/nginx.conf"), strings.Repeat("x", 3100))
	write(t, filepath.Join(remoteRoot, "site/logs/app.log"), "log line\n")
	write(t, filepath.Join(remoteRoot, "site/.env"), "SECRET=1\n")
	os.Symlink(filepath.Join(remoteRoot, "site/logs"), filepath.Join(remoteRoot, "site/logs-link"))

	r := connect(t, remoteRoot)
	es, err := sftpx.List(r, filepath.Join(remoteRoot, "site"))
	if err != nil {
		t.Fatal(err)
	}
	sftpx.SortEntries(es, sftpx.SortName, false)
	byName := map[string]sftpx.Entry{}
	for _, e := range es {
		byName[e.Name] = e
	}
	if !es[0].IsDir || !byName["logs-link"].IsDir || !byName["logs-link"].IsLink {
		t.Fatalf("folders first / symlink dir resolution failed: %+v", es)
	}
	if byName["deploy.sh"].Cat != sftpx.CatScripts || byName["nginx.conf"].Cat != sftpx.CatConfig ||
		byName[".env"].Kind != sftpx.KindSecret {
		t.Fatalf("classification wrong: %+v", byName)
	}

	// Download the tree to local.
	local := t.TempDir()
	q := sftpx.NewQueue(2)
	v := runJob(t, q, func(ctx context.Context, j *sftpx.Job) error {
		return sftpx.CopyTree(ctx, j, r, filepath.Join(remoteRoot, "site"), sftpx.Local{}, filepath.Join(local, "site"))
	})
	if v.State != sftpx.Done || v.Total != v.Done || v.Total < 3100 {
		t.Fatalf("job %+v", v)
	}
	b, err := os.ReadFile(filepath.Join(local, "site/logs/app.log"))
	if err != nil || string(b) != "log line\n" {
		t.Fatalf("copied content %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(local, "site/logs-link")); err == nil {
		t.Fatal("symlink should not be followed in tree copy")
	}

	// Upload back to a new remote folder.
	v = runJob(t, q, func(ctx context.Context, j *sftpx.Job) error {
		return sftpx.CopyTree(ctx, j, sftpx.Local{}, filepath.Join(local, "site"), r, filepath.Join(remoteRoot, "copy"))
	})
	if v.State != sftpx.Done {
		t.Fatalf("upload %+v", v)
	}
	if b, _ := os.ReadFile(filepath.Join(remoteRoot, "copy/nginx.conf")); len(b) != 3100 {
		t.Fatalf("uploaded size %d", len(b))
	}
	if fi, _ := os.Stat(filepath.Join(remoteRoot, "copy/deploy.sh")); fi == nil {
		t.Fatal("missing uploaded file")
	}

	// RemoveAll removes the tree.
	if err := sftpx.RemoveAll(r, filepath.Join(remoteRoot, "copy")); err != nil {
		t.Fatal(err)
	}
	if sftpx.Exists(r, filepath.Join(remoteRoot, "copy")) {
		t.Fatal("RemoveAll left the folder")
	}
	if n := sftpx.UniqueName(r, filepath.Join(remoteRoot, "site"), "deploy.sh"); n != "deploy (2).sh" {
		t.Fatalf("unique name %q", n)
	}
}

func TestResumeOnRetry(t *testing.T) {
	remoteRoot := t.TempDir()
	content := strings.Repeat("0123456789", 50000)
	write(t, filepath.Join(remoteRoot, "big.bin"), content)
	r := connect(t, remoteRoot)
	local := t.TempDir()
	dst := filepath.Join(local, "big.bin")
	write(t, dst, content[:123456]) // partial download

	q := sftpx.NewQueue(1)
	var wg sync.WaitGroup
	wg.Add(2)
	var views []sftpx.JobView
	var mu sync.Mutex
	firstDone := make(chan struct{})
	q.OnFinish = func(v sftpx.JobView) {
		mu.Lock()
		views = append(views, v)
		if len(views) == 1 {
			close(firstDone)
		}
		mu.Unlock()
		wg.Done()
	}
	var resumed bool
	id := q.Add("big", "h", "/big.bin", false, func(ctx context.Context, j *sftpx.Job) error {
		if !j.Resuming() {
			return io.ErrUnexpectedEOF // first attempt fails
		}
		resumed = true
		return sftpx.CopyTree(ctx, j, r, filepath.Join(remoteRoot, "big.bin"), sftpx.Local{}, dst)
	})
	select { // retry only once the first attempt has failed
	case <-firstDone:
	case <-time.After(10 * time.Second):
		t.Fatal("first attempt never finished")
	}
	q.Retry(id)
	wg.Wait()
	if !resumed || views[1].State != sftpx.Done {
		t.Fatalf("retry did not resume: %+v", views)
	}
	b, _ := os.ReadFile(dst)
	if !bytes.Equal(b, []byte(content)) {
		t.Fatalf("resumed file differs (len %d)", len(b))
	}
}

type nopCloser struct{ *bytes.Buffer }

func (nopCloser) Close() error { return nil }

func TestZip(t *testing.T) {
	remoteRoot := t.TempDir()
	write(t, filepath.Join(remoteRoot, "a/one.txt"), "one")
	write(t, filepath.Join(remoteRoot, "two.txt"), "two")
	r := connect(t, remoteRoot)
	var buf bytes.Buffer
	v := runJob(t, sftpx.NewQueue(1), func(ctx context.Context, j *sftpx.Job) error {
		return sftpx.ZipTo(ctx, j, r, []string{filepath.Join(remoteRoot, "a"), filepath.Join(remoteRoot, "two.txt")}, nopCloser{&buf})
	})
	if v.State != sftpx.Done {
		t.Fatalf("%+v", v)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names["a/one.txt"] || !names["two.txt"] || !names["a/"] {
		t.Fatalf("zip entries %v", names)
	}
}

func TestCancel(t *testing.T) {
	q := sftpx.NewQueue(1)
	var wg sync.WaitGroup
	wg.Add(1)
	var final sftpx.JobView
	var mu sync.Mutex // the job and Cancel report from their own goroutines
	started := make(chan struct{})
	id := q.Add("slow", "h", "/", false, func(ctx context.Context, j *sftpx.Job) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	q.OnChange = func() {
		mu.Lock()
		defer mu.Unlock()
		for _, v := range q.Jobs() {
			if v.ID == id && v.State == sftpx.Canceled && final.ID == 0 {
				final = v
				wg.Done()
			}
		}
	}
	<-started
	q.Cancel(id)
	wg.Wait()
	if n, _ := q.Active(); n != 0 {
		t.Fatalf("active %d", n)
	}
}

func TestNaturalSort(t *testing.T) {
	es := []sftpx.Entry{{Name: "file10"}, {Name: "file2"}, {Name: "File1"}}
	sftpx.SortEntries(es, sftpx.SortName, false)
	if es[0].Name != "File1" || es[1].Name != "file2" || es[2].Name != "file10" {
		t.Fatalf("%v", es)
	}
}
