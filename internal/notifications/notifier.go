package notifications

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/asrinfopro/vigil/internal/crypto"
	"github.com/asrinfopro/vigil/internal/db"
	"github.com/containrrr/shoutrrr"
)

// Sender abstracts shoutrrr for testing.
type Sender interface {
	Send(urls []string, message string) []error
}

// shoutrrrSender is the real implementation using shoutrrr.
type shoutrrrSender struct{}

func (s *shoutrrrSender) Send(urls []string, message string) []error {
	sender, err := shoutrrr.CreateSender(urls...)
	if err != nil {
		return []error{err}
	}
	return sender.Send(message, nil)
}

type stateKey struct {
	CheckID    int64
	SentinelID int64 // 0 for server
}

type checkState struct {
	ConsecutiveDown int
	ConsecutiveUp   int
	Notified        bool // true = we sent a DOWN alert, waiting for recovery
	Initialized     bool // false = first result, don't notify
}

// Notifier tracks check states and dispatches notifications on transitions.
type Notifier struct {
	mu            sync.Mutex
	states        map[stateKey]*checkState
	sender        Sender
	encryptionKey string
}

// New creates a new Notifier.
func New(encryptionKey string) *Notifier {
	return &Notifier{
		states:        make(map[stateKey]*checkState),
		sender:        &shoutrrrSender{},
		encryptionKey: encryptionKey,
	}
}

// newForTest creates a Notifier with a custom sender (for testing).
func newForTest(sender Sender) *Notifier {
	return &Notifier{
		states: make(map[stateKey]*checkState),
		sender: sender,
	}
}

// Process evaluates a check result and sends notifications if thresholds are reached.
func (n *Notifier) Process(check db.ActiveCheck, result db.ActiveCheckResult, hostname string) {
	if check.NotifyURLs == "" {
		return
	}

	sentinelID := int64(0)
	if result.SentinelID != nil {
		sentinelID = *result.SentinelID
	}

	key := stateKey{CheckID: check.ID, SentinelID: sentinelID}

	n.mu.Lock()
	state, exists := n.states[key]
	if !exists {
		state = &checkState{}
		n.states[key] = state
	}

	// First result ever: initialize state, don't notify
	if !state.Initialized {
		state.Initialized = true
		if result.Status != "up" {
			// Assume it was already down before we started — mark as notified
			// so we don't spam on startup, but we will notify recovery
			state.Notified = true
			state.ConsecutiveDown = check.NotifyDownThreshold
		}
		n.mu.Unlock()
		return
	}

	isDown := result.Status == "down" || result.Status == "degraded"

	if isDown {
		state.ConsecutiveDown++
		state.ConsecutiveUp = 0

		if state.ConsecutiveDown >= check.NotifyDownThreshold && !state.Notified {
			state.Notified = true
			n.mu.Unlock()

			sourceName := "server"
			if result.SentinelID != nil {
				sourceName = fmt.Sprintf("sentinel #%d", *result.SentinelID)
			}
			msg := fmt.Sprintf("🔴 ALERT: %s — %s check on %s is %s\nSource: %s\nMessage: %s",
				hostname, check.PluginType, check.Target, strings.ToUpper(result.Status), sourceName, result.Message)
			n.dispatch(check.NotifyURLs, msg)
			return
		}
	} else {
		// Status is "up"
		state.ConsecutiveUp++
		state.ConsecutiveDown = 0

		if state.ConsecutiveUp >= check.NotifyUpThreshold && state.Notified {
			state.Notified = false
			n.mu.Unlock()

			sourceName := "server"
			if result.SentinelID != nil {
				sourceName = fmt.Sprintf("sentinel #%d", *result.SentinelID)
			}
			latency := ""
			if result.LatencyMs != nil {
				latency = fmt.Sprintf("\nLatency: %dms", *result.LatencyMs)
			}
			msg := fmt.Sprintf("🟢 RECOVERY: %s — %s check on %s is back UP\nSource: %s%s",
				hostname, check.PluginType, check.Target, sourceName, latency)
			n.dispatch(check.NotifyURLs, msg)
			return
		}
	}

	n.mu.Unlock()
}

// Reset clears state for a check (e.g. when notification config changes).
func (n *Notifier) Reset(checkID int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for key := range n.states {
		if key.CheckID == checkID {
			delete(n.states, key)
		}
	}
}

// dispatch sends a notification to all configured URLs.
func (n *Notifier) dispatch(notifyURLs, message string) {
	// Decrypt URLs if encrypted
	urlsStr := notifyURLs
	if n.encryptionKey != "" {
		decrypted, err := crypto.DecryptIfNeeded(notifyURLs, n.encryptionKey)
		if err != nil {
			slog.Error("notifications: failed to decrypt notify_urls", "error", err)
			return
		}
		urlsStr = decrypted
	}

	urls := splitURLs(urlsStr)
	if len(urls) == 0 {
		return
	}

	go func() {
		slog.Info("notifications: sending", "urls_count", len(urls), "message_preview", truncate(message, 80))
		errs := n.sender.Send(urls, message)
		for _, err := range errs {
			if err != nil {
				slog.Error("notifications: send failed", "error", err)
			}
		}
	}()
}

func splitURLs(s string) []string {
	var urls []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			urls = append(urls, line)
		}
	}
	return urls
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
