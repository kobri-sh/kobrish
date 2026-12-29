package sftpx

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// State of a transfer job.
type State int

const (
	Queued State = iota
	Running
	Done
	Failed
	Canceled
)

// RunFunc performs a job; it must honor ctx and report progress via the job.
type RunFunc func(ctx context.Context, j *Job) error

// Op is what a job does.
type Op int

const (
	OpTransfer Op = iota // download or upload
	OpCopy               // paste: a copy
	OpMove               // paste: a move
)

// Job is one queued transfer (a file, a tree or a zip).
type Job struct {
	ID     int
	Name   string
	Host   string
	Remote string // remote path, for history
	Upload bool

	Op Op

	total   atomic.Int64
	done    atomic.Int64
	skipped atomic.Int64

	run      RunFunc
	resume   bool
	state    State
	err      error
	cancel   context.CancelFunc
	started  time.Time
	finished time.Time
	rate     float64
	lastDone int64
	lastAt   time.Time
}

// AddTotal grows the expected byte count (trees discover size as they walk).
func (j *Job) AddTotal(n int64) { j.total.Add(n) }

// Progress adds n transferred bytes.
func (j *Job) Progress(n int64) { j.done.Add(n) }

// Skip counts something that was left out: a link, a device.
func (j *Job) Skip() { j.skipped.Add(1) }

// Bytes returns how much was transferred, and of how much, as far as known.
func (j *Job) Bytes() (done, total int64) { return j.done.Load(), j.total.Load() }

// Resuming reports whether this run is a retry that may continue partial files.
func (j *Job) Resuming() bool { return j.resume }

// JobView is an immutable snapshot for the UI.
type JobView struct {
	ID       int
	Name     string
	Host     string
	Remote   string
	Upload   bool
	Op       Op
	State    State
	Skipped  int64 // links and the like that were left out
	Done     int64
	Total    int64
	Rate     float64 // bytes/s
	Err      error
	Finished time.Time
}

// Fraction returns progress in [0,1].
func (v JobView) Fraction() float32 {
	if v.Total <= 0 {
		if v.State == Done {
			return 1
		}
		return 0
	}
	f := float32(v.Done) / float32(v.Total)
	if f > 1 {
		f = 1
	}
	return f
}

// Queue runs jobs with bounded parallelism.
type Queue struct {
	mu       sync.Mutex
	jobs     []*Job
	nextID   int
	parallel int
	running  int
	ticking  bool

	// OnChange is called (from any goroutine) when the UI should redraw.
	OnChange func()
	// OnFinish is called once per job when it ends (from a worker goroutine).
	OnFinish func(JobView)
}

// NewQueue returns a queue running up to parallel jobs at once.
func NewQueue(parallel int) *Queue {
	if parallel < 1 {
		parallel = 1
	}
	return &Queue{parallel: parallel}
}

// SetParallel changes the concurrency limit.
func (q *Queue) SetParallel(n int) {
	if n < 1 {
		n = 1
	}
	q.mu.Lock()
	q.parallel = n
	q.mu.Unlock()
	q.schedule()
}

// Add enqueues a job.
func (q *Queue) Add(name, host, remote string, upload bool, run RunFunc) int {
	return q.AddOp(OpTransfer, name, host, remote, upload, run)
}

// AddOp enqueues a job that does op.
func (q *Queue) AddOp(op Op, name, host, remote string, upload bool, run RunFunc) int {
	q.mu.Lock()
	q.nextID++
	j := &Job{ID: q.nextID, Name: name, Host: host, Remote: remote, Upload: upload, Op: op, run: run}
	q.jobs = append(q.jobs, j)
	q.mu.Unlock()
	q.schedule()
	q.changed()
	return j.ID
}

func (q *Queue) changed() {
	if q.OnChange != nil {
		q.OnChange()
	}
}

func (q *Queue) schedule() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if q.running >= q.parallel {
			break
		}
		if j.state != Queued {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		j.state, j.cancel, j.started = Running, cancel, time.Now()
		j.lastAt, j.lastDone = j.started, j.done.Load()
		q.running++
		go q.exec(ctx, j)
	}
	if q.running > 0 && !q.ticking {
		q.ticking = true
		go q.tick()
	}
}

func (q *Queue) exec(ctx context.Context, j *Job) {
	err := j.run(ctx, j)
	q.mu.Lock()
	q.running--
	j.finished = time.Now()
	j.cancel()
	switch {
	case j.state == Canceled:
	case err == nil:
		j.state = Done
		if t := j.total.Load(); t > 0 {
			j.done.Store(t)
		}
	case errors.Is(err, context.Canceled):
		j.state = Canceled
	default:
		j.state, j.err = Failed, err
	}
	view := j.view()
	q.mu.Unlock()
	if q.OnFinish != nil && (view.State == Done || view.State == Failed) {
		q.OnFinish(view)
	}
	q.schedule()
	q.changed()
}

func (q *Queue) tick() {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		q.mu.Lock()
		now := time.Now()
		for _, j := range q.jobs {
			if j.state != Running {
				continue
			}
			d := j.done.Load()
			if dt := now.Sub(j.lastAt).Seconds(); dt >= 0.5 {
				inst := float64(d-j.lastDone) / dt
				if j.rate == 0 {
					j.rate = inst
				} else {
					j.rate = 0.7*j.rate + 0.3*inst
				}
				j.lastDone, j.lastAt = d, now
			}
		}
		idle := q.running == 0
		if idle {
			q.ticking = false
		}
		q.mu.Unlock()
		q.changed()
		if idle {
			return
		}
	}
}

// Cancel stops a queued or running job.
func (q *Queue) Cancel(id int) {
	q.mu.Lock()
	for _, j := range q.jobs {
		if j.ID == id && (j.state == Queued || j.state == Running) {
			if j.cancel != nil {
				j.cancel()
			}
			j.state = Canceled
			j.finished = time.Now()
		}
	}
	q.mu.Unlock()
	q.changed()
}

// Retry re-queues a failed or canceled job, resuming partial files.
func (q *Queue) Retry(id int) {
	q.mu.Lock()
	for _, j := range q.jobs {
		if j.ID == id && (j.state == Failed || j.state == Canceled) {
			j.state, j.err, j.rate, j.resume = Queued, nil, 0, true
			j.total.Store(0)
			j.done.Store(0)
			j.skipped.Store(0)
		}
	}
	q.mu.Unlock()
	q.schedule()
	q.changed()
}

// ClearFinished drops completed, failed and canceled jobs.
func (q *Queue) ClearFinished() {
	q.mu.Lock()
	q.jobs = filterJobs(q.jobs, func(j *Job) bool { return j.state == Queued || j.state == Running })
	q.mu.Unlock()
	q.changed()
}

func filterJobs(in []*Job, keep func(*Job) bool) []*Job {
	out := in[:0]
	for _, j := range in {
		if keep(j) {
			out = append(out, j)
		}
	}
	return out
}

// Jobs returns a snapshot, newest first.
func (q *Queue) Jobs() []JobView {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]JobView, 0, len(q.jobs))
	for i := len(q.jobs) - 1; i >= 0; i-- {
		out = append(out, q.jobs[i].view())
	}
	return out
}

// Active returns the number of queued+running jobs and their total rate.
func (q *Queue) Active() (n int, rate float64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.state == Queued || j.state == Running {
			n++
			if j.state == Running {
				rate += j.rate
			}
		}
	}
	return n, rate
}

func (j *Job) view() JobView {
	return JobView{
		ID: j.ID, Name: j.Name, Host: j.Host, Remote: j.Remote, Upload: j.Upload, Op: j.Op, Skipped: j.skipped.Load(),
		State: j.state, Done: j.done.Load(), Total: j.total.Load(), Rate: j.rate, Err: j.err,
		Finished: j.finished,
	}
}

// --- copy helpers -----------------------------------------------------------

type progWriter struct {
	ctx context.Context
	w   io.Writer
	j   *Job
}

func (p *progWriter) Write(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.w.Write(b)
	p.j.Progress(int64(n))
	return n, err
}

type progReader struct {
	ctx  context.Context
	r    io.Reader
	j    *Job
	size int64
}

func (p *progReader) Read(b []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := p.r.Read(b)
	p.j.Progress(int64(n))
	return n, err
}

// Size lets sftp.File.ReadFrom use concurrent writes.
func (p *progReader) Size() int64 { return p.size }

func copyStream(ctx context.Context, j *Job, dst io.Writer, src io.Reader, srcRemote bool, size int64) error {
	var err error
	if srcRemote {
		// sftp.File.WriteTo pipelines reads; keep it by wrapping the writer.
		_, err = io.Copy(&progWriter{ctx, dst, j}, src)
	} else {
		_, err = io.Copy(dst, &progReader{ctx, src, j, size})
	}
	if err == nil {
		err = ctx.Err()
	}
	return err
}

// CopyFile copies one regular file, resuming a shorter destination when the
// job is a retry.
func CopyFile(ctx context.Context, j *Job, src FS, srcPath string, dst FS, dstPath string) error {
	fi, err := src.Stat(srcPath)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return ErrSpecial
	}
	in, err := src.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	var offset int64
	if j.Resuming() {
		if di, err := dst.Stat(dstPath); err == nil && di.Mode().IsRegular() && di.Size() > 0 && di.Size() <= fi.Size() {
			if _, err := in.Seek(di.Size(), io.SeekStart); err == nil {
				offset = di.Size()
			}
		}
	}
	out, err := dst.OpenWrite(dstPath, offset > 0)
	if err != nil {
		return err
	}
	if m := fi.Mode().Perm(); m&0o044 != 0o044 && (src.Remote() || localModes) {
		dst.Chmod(dstPath, m|0o200) // private from the start, not only when it is complete
	}
	j.Progress(offset)
	err = copyStream(ctx, j, out, in, src.Remote(), fi.Size()-offset)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && (src.Remote() || localModes) {
		dst.Chmod(dstPath, fi.Mode().Perm())
	}
	return err
}

// localModes reports whether local files have permissions worth copying. Windows shows every file
// as rw-rw-rw-, which would let everyone on the server change an upload, and Android's shared
// storage as rw-rw----, which a web server couldn't read. The server's own default applies there.
var localModes = runtime.GOOS != "windows" && runtime.GOOS != "android"

// TreeSize sums regular file sizes under p.
func TreeSize(ctx context.Context, f FS, p string) (int64, error) {
	fi, err := f.Stat(p)
	if err != nil {
		return 0, err
	}
	if !fi.IsDir() {
		return fi.Size(), nil
	}
	kids, err := f.ReadDir(p)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, k := range kids {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		switch {
		case k.Mode()&fs.ModeSymlink != 0:
		case k.IsDir():
			n, err := TreeSize(ctx, f, f.Join(p, k.Name()))
			if err != nil {
				return 0, err
			}
			total += n
		default:
			total += k.Size()
		}
	}
	return total, nil
}

// CopyToWriter streams a single file into w (e.g. a system "save as" target).
func CopyToWriter(ctx context.Context, j *Job, src FS, srcPath string, w io.WriteCloser) error {
	defer w.Close()
	fi, err := src.Stat(srcPath)
	if err != nil {
		return err
	}
	j.AddTotal(fi.Size())
	in, err := src.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	return copyStream(ctx, j, w, in, src.Remote(), fi.Size())
}

// CopyFromReader uploads r (e.g. from the system picker) to dst.
func CopyFromReader(ctx context.Context, j *Job, r io.ReadCloser, size int64, dst FS, dstPath string) error {
	defer r.Close()
	if size > 0 {
		j.AddTotal(size)
	}
	out, err := dst.OpenWrite(dstPath, false)
	if err != nil {
		return err
	}
	err = copyStream(ctx, j, out, r, false, size)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// ZipTo streams paths (files or folders) from src into a zip written to w.
func ZipTo(ctx context.Context, j *Job, src FS, paths []string, w io.WriteCloser) error {
	defer w.Close()
	for _, p := range paths {
		n, err := TreeSize(ctx, src, p)
		if err != nil {
			return err
		}
		j.AddTotal(n)
	}
	zw := zip.NewWriter(w)
	for _, p := range paths {
		if err := zipAdd(ctx, j, zw, src, p, src.Base(p)); err != nil {
			zw.Close()
			return err
		}
	}
	return zw.Close()
}

func zipAdd(ctx context.Context, j *Job, zw *zip.Writer, src FS, p, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fi, err := src.Stat(p)
	if err != nil {
		return err
	}
	name = strings.TrimPrefix(name, "/")
	if fi.IsDir() {
		if _, err := zw.Create(name + "/"); err != nil {
			return err
		}
		kids, err := src.ReadDir(p)
		if err != nil {
			return err
		}
		for _, k := range kids {
			if k.Mode()&fs.ModeSymlink != 0 {
				continue
			}
			if err := zipAdd(ctx, j, zw, src, src.Join(p, k.Name()), name+"/"+k.Name()); err != nil {
				return err
			}
		}
		return nil
	}
	h, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	h.Name, h.Method = name, zip.Deflate
	out, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	in, err := src.Open(p)
	if err != nil {
		return err
	}
	defer in.Close()
	return copyStream(ctx, j, out, in, src.Remote(), fi.Size())
}
