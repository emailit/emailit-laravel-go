# Emailit Laravel Go

[![Tests](https://img.shields.io/github/actions/workflow/status/emailit/emailit-laravel-go/tests.yml?label=tests&style=for-the-badge&labelColor=111827)](https://github.com/emailit/emailit-laravel-go/actions)
[![Go Reference](https://img.shields.io/badge/go-reference-blue?style=for-the-badge&labelColor=111827)](https://pkg.go.dev/github.com/emailit/emailit-laravel-go/v2)
[![License](https://img.shields.io/github/license/emailit/emailit-laravel-go?style=for-the-badge&labelColor=111827)](https://github.com/emailit/emailit-laravel-go/blob/main/LICENSE)

[Laravel for Go](https://github.com/laravel/go) integration for the [Emailit](https://emailit.com) Email API. Provides a native `mail.Transport`, typed `mail.TransportOption`s for templates, scheduling, tracking, and metadata, a `laravel.Package` installer, and full access to the official [Emailit Go SDK](https://github.com/emailit/emailit-go).

## Requirements

- Go 1.27+
- `go.laravel.com` v0.3+

## Installation

```bash
go get github.com/emailit/emailit-laravel-go/v2
```

Install the package in `bootstrap/app.go`:

```go
package bootstrap

import (
	emailit "github.com/emailit/emailit-laravel-go/v2"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{
			emailit.New(),
		},
		// ...
	}
}
```

## Configuration

Add your Emailit API key and select the `emailit` mailer in `.env`:

```env
MAIL_MAILER=emailit
EMAILIT_API_KEY=your_api_key
```

Optional environment variables:

```env
EMAILIT_API_BASE=https://api.emailit.com
EMAILIT_TIMEOUT=30
```

You can also override settings in code when installing the package:

```go
Packages: []laravel.Package{
	emailit.New(func(cfg *emailit.Config) {
		cfg.Timeout = 15 * time.Second
	}),
}
```

### Multiple Mailers

Register additional Emailit mailers in `bootstrap/app.go`:

```go
Register: func(app *laravel.Registrar) error {
	app.Mailer("marketing", &emailit.Transport{
		APIKey: app.Env().String("EMAILIT_MARKETING_API_KEY", ""),
	})

	return nil
},
```

## Usage

### Using Laravel Mail (recommended)

Once configured, all `go.laravel.com/mail` features work out of the box—including views, automatic plain-text alternatives, recipients, CC/BCC, reply-to, file/disk/URL attachments, inline images, custom headers, tags, `Queue`, and failover mailers:

```go
import "go.laravel.com/mail"

err := mail.To(mail.Addr("user@example.com", "Taylor")).
	CC(mail.Addr("team@example.com")).
	Send(r, mail.Message{
		Subject: "Welcome to Our App",
		HTML:    "<h1>Welcome!</h1>",
		Text:    "Welcome!",
		Headers: map[string]string{
			"List-Unsubscribe": "<https://example.com/unsub>",
		},
		Tags: map[string]string{
			"category": "onboarding",
		},
		Attachments: []mail.Attachment{
			mail.AttachData(pdfBytes, "invoice.pdf"),
		},
	})
```

### Transport Options (Templates, Scheduling, Tracking, Metadata)

Pass Emailit-specific options in `mail.Message.Options`. Options serialize cleanly across `mail.Queue`:

```go
import (
	emailit "github.com/emailit/emailit-laravel-go/v2"
	"go.laravel.com/mail"
)

// Send using an Emailit hosted template
err := mail.To(mail.Addr("user@example.com")).Send(r, mail.Message{
	Options: []mail.TransportOption{
		emailit.Template{
			ID: "welcome_email",
			Variables: map[string]any{
				"name":    "John Doe",
				"company": "Acme Inc",
			},
		},
	},
})

// Schedule delivery, configure tracking, and attach metadata
err = mail.To(mail.Addr("user@example.com")).Queue(r, mail.Message{
	Subject: "Product Update",
	HTML:    "<p>Check out what's new!</p>",
	Options: []mail.TransportOption{
		emailit.ScheduledAt{At: "in 2 hours"},
		emailit.Tracking{Loads: emailit.Bool(true), Clicks: emailit.Bool(true)},
		emailit.Meta{Values: map[string]string{"campaign": "q4_launch"}},
	},
})
```

### Using the Emailit Go SDK Directly

Access the underlying [`emailit-go/v2`](https://github.com/emailit/emailit-go) SDK client from any handler, command, or job via `emailit.Client(ctx)` or `emailit.MustClient(ctx)`:

```go
import (
	emailitsdk "github.com/emailit/emailit-go/v2"
	emailit "github.com/emailit/emailit-laravel-go/v2"
	"go.laravel.com/web"
)

func SendDirect(r *web.Request) *web.Response {
	client, err := emailit.Client(r)
	if err != nil {
		return web.Fail(err)
	}

	sent, err := client.Emails.Send(&emailitsdk.SendEmailRequest{
		From:        "hello@yourdomain.com",
		To:          []string{"user@example.com"},
		Subject:     "Hello from Emailit",
		Html:        "<h1>Welcome!</h1>",
		ScheduledAt: "2026-12-15T10:00:00Z",
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]string{"id": sent.Id})
}
```

All services from `emailit-go/v2` are available on the client: `Emails`, `Domains`, `ApiKeys`, `Audiences`, `Subscribers`, `Templates`, `Suppressions`, `EmailVerifications`, `EmailVerificationLists`, `Webhooks`, `Contacts`, and `Events`.

## Testing

The transport uses Laravel's `httpclient`, so `httpclienttest.New` and `mailtest.New` both work cleanly in tests:

```go
client := laraveltest.New(t, bootstrap.Options(), laraveltest.Env(map[string]string{
	"MAIL_MAILER":     "emailit",
	"EMAILIT_API_KEY": "em_test_key",
}))

fake := httpclienttest.New(client).
	Respond("https://api.emailit.com/v2/emails", httpclienttest.JSON(map[string]any{"id": "em_123"}))

err := mail.To(mail.Addr("user@example.com")).Send(client.Context(), mail.Message{
	Subject: "Hello",
	Text:    "Hi",
})
```

## License

MIT — see [LICENSE](LICENSE) for details.
