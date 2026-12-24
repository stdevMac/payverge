package events

import "sync"

var (
	streamShutdownMu sync.Mutex
	streamShutdownCh = make(chan struct{})
)

// StreamsClosing is closed when the server starts to shut down. Every
// long-lived SSE loop selects on it: http.Server.Shutdown waits for active
// requests without cancelling them, so one open dashboard would otherwise use
// up the whole shutdown budget and leave no time for the worker drain and the
// database close. Ordinary requests, payments included, must not use it.
func StreamsClosing() <-chan struct{} {
	streamShutdownMu.Lock()
	defer streamShutdownMu.Unlock()
	return streamShutdownCh
}

// CloseStreams ends every SSE stream so clients reconnect to the next process.
// It is idempotent. main registers it with http.Server.RegisterOnShutdown.
func CloseStreams() {
	streamShutdownMu.Lock()
	defer streamShutdownMu.Unlock()
	select {
	case <-streamShutdownCh:
	default:
		close(streamShutdownCh)
	}
}

// ResetStreamsForTest reopens the channel after a test closed it.
func ResetStreamsForTest() {
	streamShutdownMu.Lock()
	defer streamShutdownMu.Unlock()
	streamShutdownCh = make(chan struct{})
}
