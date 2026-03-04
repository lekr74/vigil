package notifications

import (
	"database/sql"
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
	database      *sql.DB
	encryptionKey string
}

// New creates a new Notifier.
func New(database *sql.DB, encryptionKey string) *Notifier {
	return &Notifier{
		database:      database,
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

// resolveURLs resolves notification URLs for a check: host channels first, then legacy notify_urls.
func (n *Notifier) resolveURLs(check db.ActiveCheck) []string {
	// Try host-based channel URLs first
	if n.database != nil {
		encryptedURLs, err := db.ListChannelURLsForHost(n.database, check.HostID)
		if err == nil && len(encryptedURLs) > 0 {
			var urls []string
			for _, eu := range encryptedURLs {
				if n.encryptionKey != "" {
					decrypted, err := crypto.DecryptIfNeeded(eu, n.encryptionKey)
					if err != nil {
						slog.Error("notifications: failed to decrypt channel url", "error", err)
						continue
					}
					urls = append(urls, decrypted)
				} else {
					urls = append(urls, eu)
				}
			}
			if len(urls) > 0 {
				return urls
			}
		}
	}

	// Fallback: legacy notify_urls field
	if check.NotifyURLs == "" {
		return nil
	}
	urlsStr := check.NotifyURLs
	if n.encryptionKey != "" {
		decrypted, err := crypto.DecryptIfNeeded(urlsStr, n.encryptionKey)
		if err != nil {
			slog.Error("notifications: failed to decrypt notify_urls", "error", err)
			return nil
		}
		urlsStr = decrypted
	}
	return splitURLs(urlsStr)
}

// Process evaluates a check result and sends notifications if thresholds are reached.
func (n *Notifier) Process(check db.ActiveCheck, result db.ActiveCheckResult, hostname string) {
	urls := n.resolveURLs(check)
	if len(urls) == 0 {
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
			n.dispatchToURLs(urls, msg)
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
			n.dispatchToURLs(urls, msg)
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

// TestSend sends a test notification to a single URL (decrypting if needed).
func (n *Notifier) TestSend(encryptedURL, message string) error {
	url := encryptedURL
	if n.encryptionKey != "" {
		decrypted, err := crypto.DecryptIfNeeded(encryptedURL, n.encryptionKey)
		if err != nil {
			return fmt.Errorf("failed to decrypt URL: %w", err)
		}
		url = decrypted
	}
	errs := n.sender.Send([]string{url}, message)
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// dispatchToURLs sends a notification to already-resolved URLs.
func (n *Notifier) dispatchToURLs(urls []string, message string) {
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
