package notify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

// Event describes a session outcome notification.
type Event struct {
	RepoName  string `json:"repo_name"`
	PRNumber  int    `json:"pr_number"`
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Provider  string `json:"provider"`
}

// Notifier sends session outcome notifications.
type Notifier struct {
	webhookURL string
	desktop    bool
}

// New creates a Notifier from config values. If both are empty/false, Send is a no-op.
func New(webhookURL string, desktop bool) *Notifier {
	return &Notifier{webhookURL: webhookURL, desktop: desktop}
}

// Enabled returns true if at least one notification channel is configured.
func (n *Notifier) Enabled() bool {
	return n != nil && (n.webhookURL != "" || n.desktop)
}

// Send dispatches the event to all configured channels. Errors are returned
// but are not fatal; the caller should log and continue.
func (n *Notifier) Send(e Event) error {
	var firstErr error

	if n.webhookURL != "" {
		if err := n.sendWebhook(e); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if n.desktop {
		if err := n.sendDesktop(e); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return firstErr
}

func (n *Notifier) sendWebhook(e Event) error {
	body, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("marshal webhook payload: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(n.webhookURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("webhook POST: %w", err)
	}
	_ = resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("webhook returned %d", resp.StatusCode)
	}
	return nil
}

func (n *Notifier) sendDesktop(e Event) error {
	title := "Greenkeeper"
	msg := fmt.Sprintf("PR #%d in %s: %s", e.PRNumber, e.RepoName, e.Status)

	switch runtime.GOOS {
	case "darwin":
		return exec.Command("osascript", "-e",
			fmt.Sprintf(`display notification %q with title %q`, msg, title),
		).Run()
	case "linux":
		if _, err := exec.LookPath("notify-send"); err == nil {
			return exec.Command("notify-send", title, msg).Run()
		}
		return nil
	default:
		return nil
	}
}
