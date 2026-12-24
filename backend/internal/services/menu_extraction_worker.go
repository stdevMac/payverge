package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/stdevmac/payverge/backend/internal/database"
	"github.com/stdevmac/payverge/backend/internal/llm"
)

// Public error codes returned on the job row (never raw provider errors).
const (
	MenuExtractionErrLoadInputs  = "load_inputs_failed"
	MenuExtractionErrProvider    = "provider_failed"
	MenuExtractionErrEmptyResult = "empty_result"
	MenuExtractionErrTooLarge    = "menu_too_large"
	MenuExtractionErrInternal    = "internal_error"
	MenuExtractionErrMaxAttempts = "max_attempts_exceeded"
)

const (
	menuExtractionWorkerQueueSize = 64
	menuExtractionMaxAttempts     = 3
	menuExtractionJobTimeout      = 5 * time.Minute
	// menuExtractionRetryBackoff is the wait before the second attempt; it
	// doubles after that.
	menuExtractionRetryBackoff = 15 * time.Second
	// menuExtractionRetryWindow is the latest a retry may start, counted from
	// the creation of the job. The import wizard (PDFDigitizer.tsx) stops
	// waiting 5 minutes after the upload, so a later retry would pay for a
	// result nobody sees.
	menuExtractionRetryWindow = 3 * time.Minute
	// menuExtractionRetryInterval is how often the worker looks for failed jobs
	// whose scheduled retry is due and for jobs with a stale claim.
	menuExtractionRetryInterval = 30 * time.Second
)

// MenuExtractionDownloader loads verified page bytes for a job.
type MenuExtractionDownloader func(images []database.MenuExtractionImage) ([]MenuExtractionInput, error)

// MenuExtractionCleaner removes protected/legacy assets after terminal success.
type MenuExtractionCleaner func(images []database.MenuExtractionImage)

// MenuExtractionWorker claims jobs atomically and runs extraction under a
// timeout. Enqueue is non-blocking wake; the DB is the source of truth.
type MenuExtractionWorker struct {
	service    *MenuAIService
	download   MenuExtractionDownloader
	cleanup    MenuExtractionCleaner
	lease      time.Duration
	queue      chan uint
	now        func() time.Time
	maxAttempt int64
	retryEvery time.Duration

	startOnce sync.Once
	stopOnce  sync.Once
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewMenuExtractionWorker builds a worker. download/cleanup are required for
// production; tests inject fakes.
func NewMenuExtractionWorker(
	service *MenuAIService,
	download MenuExtractionDownloader,
	cleanup MenuExtractionCleaner,
) *MenuExtractionWorker {
	return &MenuExtractionWorker{
		service:    service,
		download:   download,
		cleanup:    cleanup,
		lease:      database.DefaultMenuExtractionClaimLease,
		queue:      make(chan uint, menuExtractionWorkerQueueSize),
		now:        func() time.Time { return time.Now().UTC() },
		maxAttempt: menuExtractionMaxAttempts,
		retryEvery: menuExtractionRetryInterval,
	}
}

// Start runs the background consumer until ctx is cancelled.
func (w *MenuExtractionWorker) Start(ctx context.Context) {
	w.startOnce.Do(func() {
		runCtx, cancel := context.WithCancel(ctx)
		w.cancel = cancel
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			w.loop(runCtx)
		}()
	})
}

// Stop cancels the worker and waits for the in-flight job, which goes back to
// pending (attempt refunded) rather than failing.
func (w *MenuExtractionWorker) Stop() {
	w.stopOnce.Do(func() {
		if w.cancel != nil {
			w.cancel()
		}
	})
	w.wg.Wait()
}

// Enqueue wakes the worker for jobID. It returns false when the queue is full
// and the job was dropped; the retry sweep does not pick up pending jobs, so
// the caller must tell the owner to try again.
func (w *MenuExtractionWorker) Enqueue(jobID uint) bool {
	if jobID == 0 {
		return false
	}
	select {
	case w.queue <- jobID:
		return true
	default:
		log.Printf("menu extraction worker queue full; job %d not enqueued", jobID)
		return false
	}
}

// RestorePending enqueues jobs that need work (startup recovery).
func (w *MenuExtractionWorker) RestorePending(limit int) (int, error) {
	ids, err := database.ListMenuExtractionJobsNeedingWork(w.now(), w.lease, limit)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		w.Enqueue(id)
	}
	return len(ids), nil
}

// ProcessOne claims and runs a single job (exported for tests).
func (w *MenuExtractionWorker) ProcessOne(ctx context.Context, jobID uint) {
	w.process(ctx, jobID)
}

func (w *MenuExtractionWorker) loop(ctx context.Context) {
	ticker := time.NewTicker(w.retryEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.enqueueDueRetries()
		case id := <-w.queue:
			w.process(ctx, id)
		}
	}
}

// enqueueDueRetries puts due retries on the queue. A job that is queued twice
// runs once: the claim refuses a row that is completed, owned, or failed with a
// retry in the future.
func (w *MenuExtractionWorker) enqueueDueRetries() {
	ids, err := database.ListMenuExtractionRetriesDue(w.now(), w.lease, menuExtractionWorkerQueueSize/2)
	if err != nil {
		log.Printf("menu extraction retry sweep failed: %v", err)
		return
	}
	for _, id := range ids {
		w.Enqueue(id)
	}
}

func (w *MenuExtractionWorker) process(parent context.Context, jobID uint) {
	if w.service == nil || w.download == nil {
		log.Printf("menu extraction worker misconfigured; skipping job %d", jobID)
		return
	}

	token, err := newClaimToken()
	if err != nil {
		log.Printf("menu extraction claim token error job=%d: %v", jobID, err)
		return
	}
	now := w.now()
	claim, err := database.ClaimMenuExtractionJob(jobID, token, now, w.lease)
	if err != nil {
		log.Printf("menu extraction claim failed job=%d: %v", jobID, err)
		return
	}
	if !claim.Claimed {
		// Another worker owns it, or it is already terminal.
		return
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("menu extraction job=%d panicked: %v\n%s", jobID, r, debug.Stack())
			w.fail(claim.Job, token, MenuExtractionErrInternal, false)
		}
	}()
	if claim.Job.AttemptCount > w.maxAttempt {
		_, _ = database.FailMenuExtractionJob(jobID, token, MenuExtractionErrMaxAttempts, nil, w.now())
		return
	}

	jobCtx, cancel := context.WithTimeout(parent, menuExtractionJobTimeout)
	defer cancel()

	inputs, loadErr := w.download(claim.Job.Images)
	if parent.Err() != nil {
		w.release(jobID, token)
		return
	}
	if loadErr != nil {
		log.Printf("menu extraction load inputs job=%d: %v", jobID, loadErr)
		w.fail(claim.Job, token, MenuExtractionErrLoadInputs, false)
		return
	}

	menu, extractErr := w.service.ExtractMenuFromImages(jobCtx, claim.Job.BusinessID, inputs)
	if extractErr != nil {
		if parent.Err() != nil {
			// Shutdown cancelled the call; the provider did not fail.
			w.release(jobID, token)
			return
		}
		// A provider error and the per-job timeout both count as a failed attempt.
		log.Printf("menu extraction provider job=%d: %v", jobID, extractErr)
		code := MenuExtractionErrProvider
		if errors.Is(extractErr, ErrExtractedMenuTooLarge) {
			code = MenuExtractionErrTooLarge
		}
		w.fail(claim.Job, token, code, isRetryableExtractionError(extractErr))
		return
	}
	if menu == nil {
		w.fail(claim.Job, token, MenuExtractionErrEmptyResult, false)
		return
	}

	menuJSON, _ := json.Marshal(menu)
	ok, completeErr := database.CompleteMenuExtractionJob(jobID, token, string(menuJSON), w.now())
	if completeErr != nil {
		log.Printf("menu extraction complete failed job=%d: %v", jobID, completeErr)
		return
	}
	if !ok {
		log.Printf("menu extraction complete skipped job=%d (claim lost)", jobID)
		return
	}
	if w.cleanup != nil {
		w.cleanup(claim.Job.Images)
	}
}

// fail records a failed attempt. A retry is scheduled only for a retryable
// error, while attempts are left and the owner can still be waiting for it;
// otherwise next_attempt_at stays empty, which tells the wizard to show the
// error now.
func (w *MenuExtractionWorker) fail(job database.MenuExtractionJob, token, publicCode string, retryable bool) {
	jobID := job.ID
	var next *time.Time
	if retryable && job.AttemptCount < w.maxAttempt {
		// The claim counted this attempt, so AttemptCount is at least 1.
		due := w.now().Add(menuExtractionRetryBackoff * (1 << (job.AttemptCount - 1)))
		if !due.After(job.CreatedAt.Add(menuExtractionRetryWindow)) {
			next = &due
		}
	}
	ok, err := database.FailMenuExtractionJob(jobID, token, publicCode, next, w.now())
	if err != nil {
		log.Printf("menu extraction fail write job=%d: %v", jobID, err)
		return
	}
	if !ok {
		log.Printf("menu extraction fail skipped job=%d (claim lost)", jobID)
	}
}

// isRetryableExtractionError reports whether the same request may succeed a few
// seconds later. A rejected key, missing credit, an invalid request, a spent
// budget, a policy refusal and a menu that does not fit in the output need
// somebody to change something first.
func isRetryableExtractionError(err error) bool {
	for _, permanent := range []error{
		llm.ErrAuth, llm.ErrBudgetExceeded, llm.ErrUnpricedModel, llm.ErrMissingBusinessID, llm.ErrPrivacyPolicy,
		ErrExtractedMenuTooLarge,
	} {
		if errors.Is(err, permanent) {
			return false
		}
	}
	var apiErr *llm.APIError
	if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 {
		return apiErr.Status == http.StatusRequestTimeout || apiErr.Status == http.StatusTooManyRequests
	}
	return true
}

// release returns an in-flight job to pending so the next process start picks
// it up at once instead of after the claim lease.
func (w *MenuExtractionWorker) release(jobID uint, token string) {
	ok, err := database.ReleaseMenuExtractionJob(jobID, token, w.now())
	if err != nil {
		log.Printf("menu extraction release on shutdown job=%d: %v", jobID, err)
		return
	}
	if !ok {
		log.Printf("menu extraction release skipped job=%d (claim lost)", jobID)
	}
}

func newClaimToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Global worker used by HTTP handlers. Set from main after S3/DB init.
var globalMenuExtractionWorker *MenuExtractionWorker
var globalMenuExtractionWorkerMu sync.RWMutex

// SetMenuExtractionWorker installs the process-wide worker.
func SetMenuExtractionWorker(w *MenuExtractionWorker) {
	globalMenuExtractionWorkerMu.Lock()
	defer globalMenuExtractionWorkerMu.Unlock()
	globalMenuExtractionWorker = w
}

// GetMenuExtractionWorker returns the process-wide worker (may be nil in tests).
func GetMenuExtractionWorker() *MenuExtractionWorker {
	globalMenuExtractionWorkerMu.RLock()
	defer globalMenuExtractionWorkerMu.RUnlock()
	return globalMenuExtractionWorker
}

// EnqueueMenuExtraction is a nil-safe enqueue for handlers.
func EnqueueMenuExtraction(jobID uint) error {
	w := GetMenuExtractionWorker()
	if w == nil {
		return fmt.Errorf("menu extraction worker not configured")
	}
	if !w.Enqueue(jobID) {
		return fmt.Errorf("menu extraction queue is full")
	}
	return nil
}
