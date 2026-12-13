// Package emailit integrates the [Emailit](https://emailit.com) Email API into
// [Laravel for Go](https://github.com/laravel/go).
//
// Install the package in bootstrap/app.go to register the "emailit" mail driver
// (selected via MAIL_MAILER=emailit) and bind the official Emailit Go SDK client
// into Laravel's application services:
//
//	Packages: []laravel.Package{
//		emailit.New(),
//	}
package emailit

import (
	"cmp"
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	emailitsdk "github.com/emailit/emailit-go/v2"
	laravel "go.laravel.com"
)

const (
	// Driver is the default mailer name registered with Laravel.
	Driver = "emailit"
	// DefaultBaseURL is the default Emailit API base URL.
	DefaultBaseURL = emailitsdk.DefaultBaseURL
	// DefaultTimeout is the default timeout for Emailit mail delivery requests.
	DefaultTimeout = 30 * time.Second
)

// Config holds settings for the Emailit Laravel Go package.
type Config struct {
	// APIKey is read from EMAILIT_API_KEY.
	APIKey string
	// APIBase is read from EMAILIT_API_BASE and defaults to [DefaultBaseURL].
	APIBase string
	// Timeout is read from EMAILIT_TIMEOUT (in seconds) and defaults to [DefaultTimeout].
	Timeout time.Duration
	// MailerName is the name registered with Laravel's mail subsystem (default "emailit").
	MailerName string
	// HTTPClient optionally overrides the HTTP client used by the mail transport
	// and the underlying emailit-go SDK client.
	HTTPClient *http.Client
}

// Package integrates Emailit with a Laravel for Go application.
// Install it in laravel.Options.Packages via [New].
type Package struct {
	configure []func(cfg *Config)

	mu        sync.Mutex
	cfg       Config
	transport *Transport
	client    *emailitsdk.Client
}

// New returns an Emailit [laravel.Package]. Optional configure functions run
// after environment variables are read so applications can override defaults in
// code.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: configure}
}

// Register reads EMAILIT_API_KEY, EMAILIT_API_BASE, and EMAILIT_TIMEOUT from
// app.Env(), applies any configure callbacks, registers the mail transport with
// Laravel, and registers the package in app.Services.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	timeoutSec := env.Int("EMAILIT_TIMEOUT", int(DefaultTimeout/time.Second))

	cfg := Config{
		APIKey:     env.String("EMAILIT_API_KEY", ""),
		APIBase:    env.String("EMAILIT_API_BASE", DefaultBaseURL),
		Timeout:    time.Duration(timeoutSec) * time.Second,
		MailerName: Driver,
	}

	for _, fn := range p.configure {
		if fn != nil {
			fn(&cfg)
		}
	}

	if cfg.Timeout <= 0 {
		return ErrInvalidTimeout
	}

	baseURL, err := validateBaseURL(cmp.Or(cfg.APIBase, DefaultBaseURL))
	if err != nil {
		return err
	}
	cfg.APIBase = baseURL
	cfg.MailerName = cmp.Or(strings.TrimSpace(cfg.MailerName), Driver)

	transport := &Transport{
		APIKey:     cfg.APIKey,
		APIBase:    cfg.APIBase,
		Timeout:    cfg.Timeout,
		HTTPClient: cfg.HTTPClient,
	}

	p.mu.Lock()
	p.cfg = cfg
	p.transport = transport
	p.client = nil
	p.mu.Unlock()

	app.Mailer(cfg.MailerName, transport)
	app.Services(p)

	return nil
}

// Config returns a copy of the resolved Emailit configuration.
func (p *Package) Config() Config {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.cfg
}

// Transport returns the registered [*Transport].
func (p *Package) Transport() *Transport {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.transport
}

// Client returns the lazily initialized official [emailitsdk.Client] configured
// with this package's API key and base URL, giving access to Emails, Domains,
// Templates, Webhooks, Contacts, Audiences, Subscribers, Suppressions,
// EmailVerifications, EmailVerificationLists, ApiKeys, and Events.
func (p *Package) Client() (*emailitsdk.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.client != nil {
		return p.client, nil
	}
	if strings.TrimSpace(p.cfg.APIKey) == "" {
		return nil, ErrMissingAPIKey
	}

	baseURL, err := validateBaseURL(cmp.Or(p.cfg.APIBase, DefaultBaseURL))
	if err != nil {
		return nil, err
	}

	opts := []emailitsdk.ClientOption{
		emailitsdk.WithBaseURL(baseURL),
	}
	if p.cfg.HTTPClient != nil {
		opts = append(opts, emailitsdk.WithHTTPClient(p.cfg.HTTPClient))
	} else {
		opts = append(opts, emailitsdk.WithHTTPClient(&http.Client{Timeout: p.cfg.Timeout}))
	}

	p.client = emailitsdk.NewClient(p.cfg.APIKey, opts...)
	return p.client, nil
}

// From returns the installed Emailit [*Package] from ctx's Laravel application.
// It panics if [New] was not listed in laravel.Options.Packages.
func From(ctx context.Context) *Package {
	return laravel.ServicesOf[*Package](ctx)
}

// Client returns the configured [*emailitsdk.Client] from ctx's Laravel
// application.
func Client(ctx context.Context) (*emailitsdk.Client, error) {
	return From(ctx).Client()
}

// MustClient returns the configured [*emailitsdk.Client] from ctx's Laravel
// application, panicking if Emailit is misconfigured (such as a missing API key).
func MustClient(ctx context.Context) *emailitsdk.Client {
	client, err := Client(ctx)
	if err != nil {
		panic(err)
	}

	return client
}
