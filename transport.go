package emailit

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/mail"
)

const (
	packageVersion = "2.0.1"
	userAgent      = "emailit-laravel-go/" + packageVersion
)

// Transport implements [mail.Transport] using Emailit's POST /v2/emails API.
type Transport struct {
	// APIKey is the Emailit API key (EMAILIT_API_KEY).
	APIKey string
	// APIBase overrides the Emailit API base URL. Empty defaults to
	// [DefaultBaseURL] ("https://api.emailit.com").
	APIBase string
	// Timeout limits how long a send request may take. Zero defaults to
	// [DefaultTimeout] (30s).
	Timeout time.Duration
	// HTTPClient optionally overrides the HTTP client used for sending.
	// When nil, Transport sends with Laravel's [httpclient] from ctx so
	// requests appear in traces and httpclienttest fakes intercept them.
	HTTPClient *http.Client
}

// Send delivers email through Emailit's POST /v2/emails endpoint using
// email.ID as the Idempotency-Key header.
//
// It returns [ErrMissingAPIKey] if APIKey is empty, [ErrInvalidEndpoint] if
// APIBase is invalid, an error if attachments exceed [mail.AttachmentLimit],
// or a [*mail.RejectedError] on non-2xx API responses so Laravel queue workers
// distinguish permanent 4xx rejections from retryable errors.
func (t *Transport) Send(ctx context.Context, email *mail.Email) error {
	if strings.TrimSpace(t.APIKey) == "" {
		return ErrMissingAPIKey
	}

	baseURL, err := validateBaseURL(cmp.Or(t.APIBase, DefaultBaseURL))
	if err != nil {
		return err
	}

	timeout := t.Timeout
	if timeout < 0 {
		return ErrInvalidTimeout
	}
	if timeout == 0 {
		timeout = DefaultTimeout
	}

	payload, err := buildPayload(ctx, email)
	if err != nil {
		return err
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("emailit: failed to encode email payload: %w", err)
	}

	endpoint := baseURL + "/v2/emails"
	status, body, err := t.post(ctx, endpoint, email.ID, timeout, data)
	if err != nil {
		return fmt.Errorf("emailit: couldn't send the email: %w", err)
	}

	if status < 200 || status >= 300 {
		msg := extractErrorMessage(body, status)
		return &mail.RejectedError{
			Provider: "Emailit",
			Status:   status,
			Err:      fmt.Errorf("emailit: Emailit rejected the email with HTTP %d: %s", status, msg),
		}
	}

	return nil
}

func (t *Transport) post(ctx context.Context, endpoint, idempotencyKey string, timeout time.Duration, data []byte) (int, []byte, error) {
	if t.HTTPClient != nil {
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(data))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Authorization", "Bearer "+t.APIKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}

		resp, err := t.HTTPClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()

		respBody, err := io.ReadAll(resp.Body)
		if err != nil {
			return 0, nil, err
		}

		return resp.StatusCode, respBody, nil
	}

	req := httpclient.Token(t.APIKey).
		Header("Accept", "application/json").
		Header("User-Agent", userAgent).
		Timeout(timeout).
		Body(data, "application/json")

	if idempotencyKey != "" {
		req = req.Header("Idempotency-Key", idempotencyKey)
	}

	res, err := req.Post(ctx, endpoint)
	if err != nil {
		return 0, nil, err
	}

	return res.Status, res.Body, nil
}

type attachmentPayload struct {
	Filename    string `json:"filename"`
	Content     string `json:"content,omitempty"`
	URL         string `json:"url,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	ContentID   string `json:"content_id,omitempty"`
}

type sendPayload struct {
	From        string              `json:"from"`
	To          []string            `json:"to"`
	CC          []string            `json:"cc,omitempty"`
	BCC         []string            `json:"bcc,omitempty"`
	ReplyTo     []string            `json:"reply_to,omitempty"`
	Subject     string              `json:"subject,omitempty"`
	HTML        string              `json:"html,omitempty"`
	Text        string              `json:"text,omitempty"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Meta        map[string]string   `json:"meta,omitempty"`
	Attachments []attachmentPayload `json:"attachments,omitempty"`
	Template    string              `json:"template,omitempty"`
	Variables   map[string]any      `json:"variables,omitempty"`
	ScheduledAt string              `json:"scheduled_at,omitempty"`
	Tracking    *Tracking           `json:"tracking,omitempty"`
}

func buildPayload(ctx context.Context, email *mail.Email) (*sendPayload, error) {
	p := &sendPayload{
		From:    email.From.String(),
		To:      formatAddresses(email.To),
		CC:      formatAddresses(email.CC),
		BCC:     formatAddresses(email.BCC),
		ReplyTo: formatAddresses(email.ReplyTo),
		Subject: email.Subject,
		HTML:    email.HTML,
		Text:    email.Text,
		Headers: email.Headers,
	}

	if len(email.Tags) > 0 {
		p.Meta = maps.Clone(email.Tags)
	}

	extraMeta, hasMeta, err := email.Option[Meta]()
	if err != nil {
		return nil, err
	}
	if hasMeta && len(extraMeta.Values) > 0 {
		if p.Meta == nil {
			p.Meta = make(map[string]string, len(extraMeta.Values))
		}
		maps.Copy(p.Meta, extraMeta.Values)
	}

	remaining := int64(mail.AttachmentLimit)
	for _, file := range email.Attachments {
		entry := attachmentPayload{
			Filename:    file.Name(),
			ContentType: file.ContentType(),
			ContentID:   file.ContentID(),
			URL:         file.URL(),
		}
		if entry.URL == "" {
			data, err := file.Read(ctx)
			if err != nil {
				return nil, err
			}
			if remaining -= int64(len(data)); remaining < 0 {
				return nil, fmt.Errorf("emailit: the attachment %s takes the email's attachments over %d MiB", file.Name(), mail.AttachmentLimit>>20)
			}
			entry.Content = base64.StdEncoding.EncodeToString(data)
		}
		p.Attachments = append(p.Attachments, entry)
	}

	tpl, hasTpl, err := email.Option[Template]()
	if err != nil {
		return nil, err
	}
	if hasTpl {
		if tpl.ID != "" {
			p.Template = tpl.ID
		}
		if len(tpl.Variables) > 0 {
			p.Variables = tpl.Variables
		}
	}

	sched, hasSched, err := email.Option[ScheduledAt]()
	if err != nil {
		return nil, err
	}
	if hasSched && sched.At != "" {
		p.ScheduledAt = sched.At
	}

	tracking, hasTracking, err := email.Option[Tracking]()
	if err != nil {
		return nil, err
	}
	if hasTracking && (tracking.Loads != nil || tracking.Clicks != nil) {
		p.Tracking = &tracking
	}

	return p, nil
}

func formatAddresses(list []mail.Address) []string {
	if len(list) == 0 {
		return nil
	}

	formatted := make([]string, len(list))
	for i, address := range list {
		formatted[i] = address.String()
	}

	return formatted
}

func validateBaseURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", ErrInvalidEndpoint
	}
	if (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return "", ErrInvalidEndpoint
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}

func extractErrorMessage(body []byte, status int) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err == nil {
		if errVal, ok := parsed["error"]; ok {
			switch e := errVal.(type) {
			case string:
				if m, ok := parsed["message"].(string); ok && m != "" {
					return e + ": " + m
				}
				if d, ok := parsed["details"].(string); ok && d != "" {
					return e + ": " + d
				}
				if errs, ok := parsed["validation_errors"].([]any); ok && len(errs) > 0 {
					var parts []string
					for _, item := range errs {
						if s, ok := item.(string); ok && s != "" {
							parts = append(parts, s)
						}
					}
					if len(parts) > 0 {
						return e + ": " + strings.Join(parts, "; ")
					}
				}
				if e != "" {
					return e
				}
			case map[string]any:
				if m, ok := e["message"].(string); ok && m != "" {
					return m
				}
			}
		}
		if m, ok := parsed["message"].(string); ok && m != "" {
			return m
		}
	}

	trimmed := strings.TrimSpace(string(body))
	if trimmed != "" {
		return trimmed
	}

	return fmt.Sprintf("API request failed with status %d", status)
}
