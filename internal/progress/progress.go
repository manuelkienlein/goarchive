// Package progress defines backend-neutral progress events. Services emit
// events without knowing whether a CLI, log collector, or no UI consumes them.
package progress

import (
	"io"
	"sync"
	"time"
)

// Phase identifies a user-visible unit of work.
type Phase string

const (
	PhaseConnect       Phase = "connect"
	PhaseList          Phase = "list"
	PhaseScan          Phase = "scan"
	PhaseDetect        Phase = "detect"
	PhaseHash          Phase = "hash"
	PhaseInventory     Phase = "inventory"
	PhasePrepare       Phase = "prepare"
	PhasePackage       Phase = "package"
	PhaseModernize     Phase = "modernize"
	PhaseModernizeFile Phase = "modernize-file"
	PhaseConvert       Phase = "convert"
	PhaseValidate      Phase = "validate"
	PhasePublish       Phase = "publish"
	PhaseSpool         Phase = "spool"
	PhaseUploadPrepare Phase = "upload-prepare"
	PhaseUpload        Phase = "upload"
	PhaseDownload      Phase = "download"
	PhaseVerify        Phase = "verify"
	PhaseRestore       Phase = "restore"
	PhaseDelete        Phase = "delete"
)

// Event is a point-in-time progress snapshot. Total may be zero when the
// amount of work is not known in advance.
type Event struct {
	Phase   Phase
	Object  string
	Detail  string
	Current int64
	Total   int64
	Done    bool
}

// Reporter receives progress snapshots. Implementations must be safe for calls
// from multiple goroutines because packaging and remote uploads can overlap.
type Reporter interface {
	Report(Event)
}

// ReporterFunc adapts a function to Reporter.
type ReporterFunc func(Event)

func (f ReporterFunc) Report(event Event) {
	if f != nil {
		f(event)
	}
}

// Tracker reports monotonically increasing byte or item counts while limiting
// noisy streams to roughly ten UI updates per second.
type Tracker struct {
	mu       sync.Mutex
	reporter Reporter
	event    Event
	last     time.Time
	interval time.Duration
}

// NewTracker creates a tracker and immediately reports its initial state.
func NewTracker(reporter Reporter, phase Phase, object string, total int64) *Tracker {
	tracker := &Tracker{
		reporter: reporter,
		event:    Event{Phase: phase, Object: object, Total: total},
		interval: 100 * time.Millisecond,
	}
	tracker.emit(true)
	return tracker
}

// Add advances the current count.
func (t *Tracker) Add(delta int64) {
	if t == nil || delta <= 0 {
		return
	}
	t.mu.Lock()
	t.event.Current += delta
	t.emitLocked(false)
	t.mu.Unlock()
}

// Set updates the current count when work is resumed or measured externally.
func (t *Tracker) Set(current int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if current > t.event.Current {
		t.event.Current = current
	}
	t.emitLocked(false)
	t.mu.Unlock()
}

// SetTotal supplies a total that becomes known after an operation has started,
// for example after S3 returns an object's Content-Length.
func (t *Tracker) SetTotal(total int64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.event.Total = total
	t.emitLocked(true)
	t.mu.Unlock()
}

// SetDetail updates the short description of the item currently being
// processed. Updates remain rate-limited so large directory trees do not
// overwhelm a terminal renderer.
func (t *Tracker) SetDetail(detail string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.event.Detail = detail
	t.emitLocked(false)
	t.mu.Unlock()
}

// SetDetailImmediate publishes the current item immediately. It is intended
// for comparatively coarse work such as starting a file conversion.
func (t *Tracker) SetDetailImmediate(detail string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.event.Detail = detail
	t.emitLocked(true)
	t.mu.Unlock()
}

// Done emits the final snapshot even when the throttling interval has not
// elapsed.
func (t *Tracker) Done() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.event.Detail = ""
	t.event.Done = true
	t.emitLocked(true)
	t.mu.Unlock()
}

func (t *Tracker) emit(force bool) {
	t.mu.Lock()
	t.emitLocked(force)
	t.mu.Unlock()
}

func (t *Tracker) emitLocked(force bool) {
	if t.reporter == nil {
		return
	}
	now := time.Now()
	if !force && !t.last.IsZero() && now.Sub(t.last) < t.interval {
		return
	}
	t.last = now
	t.reporter.Report(t.event)
}

// Reader advances a tracker for every successfully read byte.
type Reader struct {
	Source    io.Reader
	Tracker   *Tracker
	DoneOnEOF bool
}

func (r Reader) Read(buffer []byte) (int, error) {
	read, err := r.Source.Read(buffer)
	if read > 0 {
		r.Tracker.Add(int64(read))
	}
	if err == io.EOF && r.DoneOnEOF {
		r.Tracker.Done()
	}
	return read, err
}

// ReadCloser combines a tracked reader with the source close operation.
type ReadCloser struct {
	Reader
	Closer io.Closer
}

func (r *ReadCloser) Close() error {
	return r.Closer.Close()
}
