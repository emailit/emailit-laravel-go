package emailit_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	emailitsdk "github.com/emailit/emailit-go/v2"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	emailit "github.com/emailit/emailit-laravel-go/v2"
)

func TestPackageRegistersMailerFromEnvironmentAndExposesSDKClient(t *testing.T) {
	var capturedPath, capturedAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/emails":
			_, _ = io.WriteString(w, `{"object":"email","id":"em_env_1","status":"pending"}`)
		case "/v2/templates":
			_, _ = io.WriteString(w, `{"data":[{"id":"tem_1","name":"Welcome"}],"page":1,"per_page":20,"total":1,"total_pages":1}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{emailit.New()},
	}, laraveltest.Env(map[string]string{
		"MAIL_MAILER":      "emailit",
		"EMAILIT_API_KEY":  "em_env_secret",
		"EMAILIT_API_BASE": srv.URL,
		"EMAILIT_TIMEOUT":  "45",
	}))

	ctx := client.Context()
	pkg := emailit.From(ctx)
	cfg := pkg.Config()
	if cfg.APIKey != "em_env_secret" {
		t.Errorf("APIKey = %q, want em_env_secret", cfg.APIKey)
	}
	if cfg.APIBase != srv.URL {
		t.Errorf("APIBase = %q, want %q", cfg.APIBase, srv.URL)
	}
	if cfg.Timeout != 45*time.Second {
		t.Errorf("Timeout = %v, want 45s", cfg.Timeout)
	}

	// Send via Laravel's default mail subsystem (MAIL_MAILER=emailit).
	if err := mail.To(mail.Addr("user@example.test")).Send(ctx, mail.Message{
		Subject: "Hello from Laravel Go",
		Text:    "Body",
	}); err != nil {
		t.Fatalf("mail.Send failed: %v", err)
	}
	if capturedPath != "/v2/emails" || capturedAuth != "Bearer em_env_secret" {
		t.Errorf("mail send got path=%q auth=%q", capturedPath, capturedAuth)
	}

	// Resolve the underlying emailit-go SDK client and verify singleton + API access.
	sdk1, err := emailit.Client(ctx)
	if err != nil {
		t.Fatalf("emailit.Client failed: %v", err)
	}
	sdk2 := emailit.MustClient(ctx)
	if sdk1 != sdk2 {
		t.Errorf("expected cached singleton *emailitsdk.Client")
	}
	if sdk1.GetApiKey() != "em_env_secret" || sdk1.GetBaseURL() != srv.URL {
		t.Errorf("SDK client key=%q base=%q", sdk1.GetApiKey(), sdk1.GetBaseURL())
	}

	templates, err := sdk1.Templates.List(nil)
	if err != nil {
		t.Fatalf("sdk.Templates.List failed: %v", err)
	}
	if len(templates.Data) != 1 || templates.Data[0].Id != "tem_1" {
		t.Errorf("templates = %#v", templates.Data)
	}
	if capturedPath != "/v2/templates" || capturedAuth != "Bearer em_env_secret" {
		t.Errorf("SDK call got path=%q auth=%q", capturedPath, capturedAuth)
	}

	sent, err := sdk1.Emails.Send(&emailitsdk.SendEmailRequest{
		From:    "hello@example.test",
		To:      []string{"user@example.test"},
		Subject: "Direct SDK",
		Text:    "Hi",
	})
	if err != nil {
		t.Fatalf("sdk.Emails.Send failed: %v", err)
	}
	if sent.Id != "em_env_1" {
		t.Errorf("sent.Id = %q, want em_env_1", sent.Id)
	}
}

func TestPackageConfigureCallbackAndCustomMailerName(t *testing.T) {
	srv, got := mockEmailitServer(t, http.StatusOK, `{"id":"em_marketing_1"}`)

	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{
			emailit.New(func(cfg *emailit.Config) {
				cfg.APIKey = "em_override_key"
				cfg.APIBase = srv.URL
				cfg.MailerName = "marketing"
				cfg.Timeout = 15 * time.Second
			}),
		},
	})

	if err := mail.Use("marketing").To(mail.Addr("sub@example.test")).Send(client.Context(), mail.Message{
		Subject: "Campaign",
		HTML:    "<p>News</p>",
	}); err != nil {
		t.Fatalf("mail.Use(marketing).Send failed: %v", err)
	}

	if got.header.Get("Authorization") != "Bearer em_override_key" {
		t.Errorf("Authorization = %q", got.header.Get("Authorization"))
	}
}

func TestPackageBootsWithoutAPIKeyWhenLogMailerSelected(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{emailit.New()},
	}, laraveltest.Env(map[string]string{
		"MAIL_MAILER": "log",
	}))

	_, err := emailit.Client(client.Context())
	if !errors.Is(err, emailit.ErrMissingAPIKey) {
		t.Errorf("Client() error = %v, want ErrMissingAPIKey", err)
	}
}

func TestPackageRejectsInvalidEndpointAndTimeoutAtStartup(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(map[string]string{"EMAILIT_API_BASE": "not-a-url"}),
		Packages: []laravel.Package{
			emailit.New(),
		},
	})
	if !errors.Is(err, emailit.ErrInvalidEndpoint) {
		t.Errorf("invalid base URL error = %v, want ErrInvalidEndpoint", err)
	}

	_, err = laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(map[string]string{"EMAILIT_TIMEOUT": "0"}),
		Packages: []laravel.Package{
			emailit.New(),
		},
	})
	if !errors.Is(err, emailit.ErrInvalidTimeout) {
		t.Errorf("zero timeout error = %v, want ErrInvalidTimeout", err)
	}
}
