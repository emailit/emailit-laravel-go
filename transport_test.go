package emailit_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	emailit "github.com/emailit/emailit-laravel-go/v2"
)

func appContext(t *testing.T) context.Context {
	t.Helper()

	return laraveltest.New(t, laravel.Options{Config: laraveltest.Config()}).Context()
}

func renderEmail(t *testing.T, msg mail.Message) *mail.Email {
	t.Helper()

	mailer, err := mail.New(mail.Options{
		Config:     config.Default(),
		Transports: map[string]mail.Transport{"log": mail.LogTransport{}},
	})
	if err != nil {
		t.Fatal(err)
	}

	rendered, err := mailer.
		To(mail.Addr("alice@example.test", "Alice"), mail.Addr("bob@example.test")).
		Render(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}

	return rendered
}

type capturedRequest struct {
	method string
	path   string
	header http.Header
	body   map[string]any
}

func mockEmailitServer(t *testing.T, status int, responseBody string) (*httptest.Server, *capturedRequest) {
	t.Helper()

	got := &capturedRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method = r.Method
		got.path = r.URL.Path
		got.header = r.Header.Clone()

		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &got.body); err != nil {
				t.Errorf("failed to decode request JSON: %v", err)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, responseBody)
	}))
	t.Cleanup(srv.Close)

	return srv, got
}

func TestSendPostsFullEmailPayload(t *testing.T) {
	srv, got := mockEmailitServer(t, http.StatusOK, `{"object":"email","id":"em_full_123","status":"pending"}`)

	rendered := renderEmail(t, mail.Message{
		From:    mail.Addr("sender@example.test", "Acme Sender"),
		CC:      []mail.Address{mail.Addr("cc@example.test")},
		BCC:     []mail.Address{mail.Addr("bcc1@example.test"), mail.Addr("bcc2@example.test")},
		ReplyTo: []mail.Address{mail.Addr("support@example.test", "Support"), mail.Addr("sales@example.test")},
		Subject: "Welcome aboard",
		HTML:    `<h1>Hello</h1><img src="cid:logo">`,
		Text:    "Hello plain text",
		Headers: map[string]string{
			"X-Custom-Header":  "custom-value",
			"List-Unsubscribe": "<https://example.test/unsub>",
		},
		Tags: map[string]string{
			"category": "onboarding",
			"env":      "staging",
		},
		Attachments: []mail.Attachment{
			mail.AttachData([]byte("pdf-bytes"), "invoice.pdf").WithMime("application/pdf"),
			mail.AttachURL("https://cdn.example.test/guide.pdf").As("guide.pdf").WithMime("application/pdf"),
		},
		Inline: map[string]mail.Attachment{
			"logo": mail.AttachData([]byte("png-bytes"), "logo.png").WithMime("image/png"),
		},
		Options: []mail.TransportOption{
			emailit.Meta{Values: map[string]string{"env": "production", "plan": "enterprise"}},
			emailit.ScheduledAt{At: "2026-12-20T09:00:00Z"},
			emailit.Tracking{Loads: emailit.Bool(true), Clicks: emailit.Bool(false)},
		},
	})

	transport := &emailit.Transport{
		APIKey:  "em_test_key",
		APIBase: srv.URL,
	}

	if err := transport.Send(appContext(t), rendered); err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	if got.method != http.MethodPost {
		t.Errorf("method = %q, want POST", got.method)
	}
	if got.path != "/v2/emails" {
		t.Errorf("path = %q, want /v2/emails", got.path)
	}
	if auth := got.header.Get("Authorization"); auth != "Bearer em_test_key" {
		t.Errorf("Authorization = %q, want Bearer em_test_key", auth)
	}
	if idem := got.header.Get("Idempotency-Key"); idem != rendered.ID {
		t.Errorf("Idempotency-Key = %q, want %q", idem, rendered.ID)
	}
	if !strings.HasPrefix(got.header.Get("User-Agent"), "emailit-laravel-go/") {
		t.Errorf("User-Agent = %q, want emailit-laravel-go/ prefix", got.header.Get("User-Agent"))
	}

	want := map[string]any{
		"from":     `"Acme Sender" <sender@example.test>`,
		"to":       []any{`"Alice" <alice@example.test>`, "bob@example.test"},
		"cc":       []any{"cc@example.test"},
		"bcc":      []any{"bcc1@example.test", "bcc2@example.test"},
		"reply_to": []any{`"Support" <support@example.test>`, "sales@example.test"},
		"subject":  "Welcome aboard",
		"html":     `<h1>Hello</h1><img src="cid:logo">`,
		"text":     "Hello plain text",
		"headers": map[string]any{
			"X-Custom-Header":  "custom-value",
			"List-Unsubscribe": "<https://example.test/unsub>",
		},
		"meta": map[string]any{
			"category": "onboarding",
			"env":      "production",
			"plan":     "enterprise",
		},
		"attachments": []any{
			map[string]any{
				"filename":     "invoice.pdf",
				"content":      "cGRmLWJ5dGVz",
				"content_type": "application/pdf",
			},
			map[string]any{
				"filename":     "guide.pdf",
				"url":          "https://cdn.example.test/guide.pdf",
				"content_type": "application/pdf",
			},
			map[string]any{
				"filename":     "logo.png",
				"content":      "cG5nLWJ5dGVz",
				"content_type": "image/png",
				"content_id":   "logo",
			},
		},
		"scheduled_at": "2026-12-20T09:00:00Z",
		"tracking": map[string]any{
			"loads":  true,
			"clicks": false,
		},
	}

	if !reflect.DeepEqual(got.body, want) {
		t.Errorf("payload mismatch:\ngot:  %#v\nwant: %#v", got.body, want)
	}
}

func TestSendOmitsUnsetOptionalFields(t *testing.T) {
	srv, got := mockEmailitServer(t, http.StatusOK, `{"id":"em_min_1"}`)

	rendered := renderEmail(t, mail.Message{
		Subject: "Plain",
		Text:    "Just text",
	})

	transport := &emailit.Transport{
		APIKey:  "em_key",
		APIBase: srv.URL + "/",
	}

	if err := transport.Send(appContext(t), rendered); err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	want := map[string]any{
		"from":    `"Laravel" <hello@example.com>`,
		"to":      []any{`"Alice" <alice@example.test>`, "bob@example.test"},
		"subject": "Plain",
		"text":    "Just text",
	}

	if !reflect.DeepEqual(got.body, want) {
		t.Errorf("payload mismatch:\ngot:  %#v\nwant: %#v", got.body, want)
	}
}

func TestSendWithTemplateOptionAndQueueRoundTrip(t *testing.T) {
	srv, got := mockEmailitServer(t, http.StatusOK, `{"id":"em_tpl_1"}`)

	rendered := renderEmail(t, mail.Message{
		Headers: map[string]string{"X-Origin": "queue"},
		Tags:    map[string]string{"kind": "welcome"},
		Options: []mail.TransportOption{
			emailit.Template{
				ID:        "welcome_email",
				Variables: map[string]any{"name": "Taylor", "seats": float64(5)},
			},
			emailit.ScheduledAt{At: "in 10 minutes"},
			emailit.TrackingDisabled(),
		},
	})

	// Round-trip through JSON exactly as Laravel's mail queue worker does.
	encoded, err := rendered.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	var decoded mail.Email
	if err := decoded.UnmarshalJSON(encoded); err != nil {
		t.Fatalf("UnmarshalJSON failed: %v", err)
	}

	transport := &emailit.Transport{
		APIKey:  "em_queue_key",
		APIBase: srv.URL,
	}

	if err := transport.Send(appContext(t), &decoded); err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	if got.body["template"] != "welcome_email" {
		t.Errorf("template = %v, want welcome_email", got.body["template"])
	}
	wantVars := map[string]any{"name": "Taylor", "seats": float64(5)}
	if !reflect.DeepEqual(got.body["variables"], wantVars) {
		t.Errorf("variables = %#v, want %#v", got.body["variables"], wantVars)
	}
	if got.body["scheduled_at"] != "in 10 minutes" {
		t.Errorf("scheduled_at = %v, want 'in 10 minutes'", got.body["scheduled_at"])
	}
	wantTracking := map[string]any{"loads": false, "clicks": false}
	if !reflect.DeepEqual(got.body["tracking"], wantTracking) {
		t.Errorf("tracking = %#v, want %#v", got.body["tracking"], wantTracking)
	}
	if !reflect.DeepEqual(got.body["headers"], map[string]any{"X-Origin": "queue"}) {
		t.Errorf("headers = %#v", got.body["headers"])
	}
	if !reflect.DeepEqual(got.body["meta"], map[string]any{"kind": "welcome"}) {
		t.Errorf("meta = %#v", got.body["meta"])
	}
}

func TestSendWorksWithLaravelHTTPClientFake(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{emailit.New()},
	}, laraveltest.Env(map[string]string{
		"MAIL_MAILER":     "emailit",
		"EMAILIT_API_KEY": "em_fake_key",
	}))

	fake := httpclienttest.New(client).
		Respond("https://api.emailit.com/v2/emails", httpclienttest.JSON(map[string]any{
			"id":     "em_fake_1",
			"status": "pending",
		}))

	err := mail.To(mail.Addr("user@example.test")).Send(client.Context(), mail.Message{
		Subject: "Via Fake HTTP",
		HTML:    "<p>Hi</p>",
	})
	if err != nil {
		t.Fatalf("mail.Send failed: %v", err)
	}

	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://api.emailit.com/v2/emails" &&
			req.Header.Get("Authorization") == "Bearer em_fake_key"
	})
}

func TestSendMapsAPIRejectionsAndPermanentClassification(t *testing.T) {
	cases := []struct {
		status    int
		body      string
		wantMsg   string
		permanent bool
	}{
		{
			status:    http.StatusBadRequest,
			body:      `{"error":"Validation failed","validation_errors":["Invalid from","Invalid to"]}`,
			wantMsg:   "Validation failed: Invalid from; Invalid to",
			permanent: true,
		},
		{
			status:    http.StatusUnauthorized,
			body:      `{"error":"Unauthorized","message":"Invalid API key"}`,
			wantMsg:   "Unauthorized: Invalid API key",
			permanent: true,
		},
		{
			status:    http.StatusUnprocessableEntity,
			body:      `{"error":"Unprocessable Entity","details":"Domain not verified"}`,
			wantMsg:   "Unprocessable Entity: Domain not verified",
			permanent: true,
		},
		{
			status:    http.StatusTooManyRequests,
			body:      `{"error":{"message":"Rate limit exceeded"}}`,
			wantMsg:   "Rate limit exceeded",
			permanent: false,
		},
		{
			status:    http.StatusInternalServerError,
			body:      "Internal Server Error",
			wantMsg:   "Internal Server Error",
			permanent: false,
		},
	}

	for _, tc := range cases {
		srv, _ := mockEmailitServer(t, tc.status, tc.body)
		transport := &emailit.Transport{
			APIKey:  "em_err_key",
			APIBase: srv.URL,
		}

		err := transport.Send(appContext(t), renderEmail(t, mail.Message{Subject: "Err", Text: "Hi"}))
		if err == nil {
			t.Fatalf("HTTP %d: expected error, got nil", tc.status)
		}
		if !strings.Contains(err.Error(), tc.wantMsg) {
			t.Errorf("HTTP %d: error %q does not contain %q", tc.status, err.Error(), tc.wantMsg)
		}

		rejected, ok := errors.AsType[*mail.RejectedError](err)
		if !ok {
			t.Fatalf("HTTP %d: expected *mail.RejectedError, got %T", tc.status, err)
		}
		if rejected.Provider != "Emailit" || rejected.Status != tc.status {
			t.Errorf("HTTP %d: got provider=%q status=%d", tc.status, rejected.Provider, rejected.Status)
		}
		if rejected.Permanent() != tc.permanent {
			t.Errorf("HTTP %d: Permanent() = %v, want %v", tc.status, rejected.Permanent(), tc.permanent)
		}
	}
}

func TestSendValidatesConfigurationAndSupportsCustomHTTPClient(t *testing.T) {
	email := renderEmail(t, mail.Message{Subject: "Check", Text: "Hi"})

	if err := (&emailit.Transport{}).Send(context.Background(), email); !errors.Is(err, emailit.ErrMissingAPIKey) {
		t.Errorf("missing key error = %v, want ErrMissingAPIKey", err)
	}

	if err := (&emailit.Transport{APIKey: "k", APIBase: "ftp://api.emailit.com"}).Send(context.Background(), email); !errors.Is(err, emailit.ErrInvalidEndpoint) {
		t.Errorf("invalid endpoint error = %v, want ErrInvalidEndpoint", err)
	}

	if err := (&emailit.Transport{APIKey: "k", Timeout: -1 * time.Second}).Send(context.Background(), email); !errors.Is(err, emailit.ErrInvalidTimeout) {
		t.Errorf("negative timeout error = %v, want ErrInvalidTimeout", err)
	}

	// Custom HTTPClient works directly with context.Background() (no Laravel scope required).
	srv, got := mockEmailitServer(t, http.StatusOK, `{"id":"em_custom_http"}`)
	transport := &emailit.Transport{
		APIKey:     "em_direct_key",
		APIBase:    srv.URL,
		HTTPClient: srv.Client(),
	}
	if err := transport.Send(context.Background(), email); err != nil {
		t.Fatalf("Send with custom HTTPClient failed: %v", err)
	}
	if got.header.Get("Authorization") != "Bearer em_direct_key" {
		t.Errorf("Authorization = %q", got.header.Get("Authorization"))
	}
}
