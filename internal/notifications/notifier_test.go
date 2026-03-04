package notifications

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/db"
)

// mockSender records all sent messages for assertions.
type mockSender struct {
	mu       sync.Mutex
	messages []sentMessage
}

type sentMessage struct {
	URLs    []string
	Message string
}

func (m *mockSender) Send(urls []string, message string) []error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.messages = append(m.messages, sentMessage{URLs: urls, Message: message})
	return nil
}

func (m *mockSender) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.messages)
}

func (m *mockSender) last() sentMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.messages[len(m.messages)-1]
}

func makeCheck(notifyURLs string, downThreshold, upThreshold int) db.ActiveCheck {
	return db.ActiveCheck{
		ID:                  1,
		HostID:              10,
		PluginType:          "ping",
		Target:              "192.168.1.1",
		NotifyURLs:          notifyURLs,
		NotifyDownThreshold: downThreshold,
		NotifyUpThreshold:   upThreshold,
	}
}

func makeResult(status string, sentinelID *int64) db.ActiveCheckResult {
	latency := 42
	return db.ActiveCheckResult{
		CheckID:    1,
		SentinelID: sentinelID,
		Status:     status,
		LatencyMs:  &latency,
		Message:    "test message",
		Timestamp:  time.Now(),
	}
}

func TestDownThreshold(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 3, 1)

	// First result: initialization, no notification
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(10 * time.Millisecond) // allow goroutine to complete
	if mock.count() != 0 {
		t.Fatal("expected no notification on initialization")
	}

	// 1st down — no notification (threshold=3)
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(10 * time.Millisecond)
	if mock.count() != 0 {
		t.Fatal("expected no notification after 1st down")
	}

	// 2nd down — still no notification
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(10 * time.Millisecond)
	if mock.count() != 0 {
		t.Fatal("expected no notification after 2nd down")
	}

	// 3rd down — notification!
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond) // goroutine dispatch
	if mock.count() != 1 {
		t.Fatalf("expected 1 notification after 3rd down, got %d", mock.count())
	}
	msg := mock.last().Message
	if !strings.Contains(msg, "ALERT") || !strings.Contains(msg, "DOWN") {
		t.Fatalf("expected DOWN alert, got: %s", msg)
	}
}

func TestNoDoubleNotification(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 2, 1)

	// Init with up
	n.Process(check, makeResult("up", nil), "host1")

	// 2 downs → 1 notification
	n.Process(check, makeResult("down", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 notification, got %d", mock.count())
	}

	// More downs — no additional notification
	n.Process(check, makeResult("down", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected still 1 notification, got %d", mock.count())
	}
}

func TestRecoveryNotification(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 2, 1)

	// Init with up
	n.Process(check, makeResult("up", nil), "host1")

	// Trigger down alert
	n.Process(check, makeResult("down", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 DOWN notification, got %d", mock.count())
	}

	// Recovery
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 2 {
		t.Fatalf("expected 2 notifications (down + recovery), got %d", mock.count())
	}
	msg := mock.last().Message
	if !strings.Contains(msg, "RECOVERY") || !strings.Contains(msg, "UP") {
		t.Fatalf("expected RECOVERY message, got: %s", msg)
	}
}

func TestNoRecoveryWithoutPriorAlert(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 5, 1)

	// Init with up
	n.Process(check, makeResult("up", nil), "host1")

	// 1 down then recovery — threshold not reached, no alert
	n.Process(check, makeResult("down", nil), "host1")
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 0 {
		t.Fatalf("expected no notifications, got %d", mock.count())
	}
}

func TestInitialDownNoNotification(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 1, 1)

	// First result is down — should not notify (initialization)
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 0 {
		t.Fatal("expected no notification on initial down")
	}

	// But recovery should work after that
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 recovery notification, got %d", mock.count())
	}
}

func TestEmptyURLsNoNotification(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("", 1, 1) // empty URLs

	n.Process(check, makeResult("up", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 0 {
		t.Fatal("expected no notifications with empty URLs")
	}
}

func TestDegradedTreatedAsDown(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 2, 1)

	// Init
	n.Process(check, makeResult("up", nil), "host1")

	// Degraded counts toward down threshold
	n.Process(check, makeResult("degraded", nil), "host1")
	n.Process(check, makeResult("degraded", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 notification for degraded, got %d", mock.count())
	}
	if !strings.Contains(mock.last().Message, "DEGRADED") {
		t.Fatal("expected DEGRADED in message")
	}
}

func TestSeparateStatePerSentinel(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 1, 1)

	sentinel1 := int64(1)
	sentinel2 := int64(2)

	// Init both
	n.Process(check, makeResult("up", &sentinel1), "host1")
	n.Process(check, makeResult("up", &sentinel2), "host1")

	// Sentinel 1 goes down — notification
	n.Process(check, makeResult("down", &sentinel1), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 notification for sentinel 1, got %d", mock.count())
	}

	// Sentinel 2 still up — no additional notification
	n.Process(check, makeResult("up", &sentinel2), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected still 1 notification, got %d", mock.count())
	}
}

func TestRecoveryThreshold(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 1, 3) // recovery needs 3 consecutive ups

	// Init, then trigger down
	n.Process(check, makeResult("up", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 DOWN notification, got %d", mock.count())
	}

	// 1st up — no recovery yet
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatal("expected no recovery after 1st up")
	}

	// 2nd up — still no recovery
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatal("expected no recovery after 2nd up")
	}

	// 3rd up — recovery!
	n.Process(check, makeResult("up", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 2 {
		t.Fatalf("expected 2 notifications (down + recovery), got %d", mock.count())
	}
}

func TestReset(t *testing.T) {
	mock := &mockSender{}
	n := newForTest(mock)
	check := makeCheck("slack://token", 1, 1)

	// Init + down alert
	n.Process(check, makeResult("up", nil), "host1")
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected 1 notification, got %d", mock.count())
	}

	// Reset clears state
	n.Reset(check.ID)

	// Now it's like a fresh start — first result is init, no notification
	n.Process(check, makeResult("down", nil), "host1")
	time.Sleep(50 * time.Millisecond)
	if mock.count() != 1 {
		t.Fatalf("expected still 1 notification after reset, got %d", mock.count())
	}
}
