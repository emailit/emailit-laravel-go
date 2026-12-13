package emailit

import "errors"

var (
	// ErrMissingAPIKey is returned when EMAILIT_API_KEY is not configured.
	ErrMissingAPIKey = errors.New("emailit: the mailer has no API key: set EMAILIT_API_KEY")
	// ErrInvalidEndpoint is returned when EMAILIT_API_BASE is not a valid absolute HTTP(S) URL.
	ErrInvalidEndpoint = errors.New("emailit: API base URL must be an absolute HTTP(S) URL without credentials, query, or fragment")
	// ErrInvalidTimeout is returned when the configured request timeout is not positive.
	ErrInvalidTimeout = errors.New("emailit: timeout must be greater than zero")
)
