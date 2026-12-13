package emailit

// Template renders an email using an Emailit hosted template instead of (or as
// a fallback for) inline HTML or text content.
//
// Pass Template in [mail.Message.Options]:
//
//	mail.Message{
//		Options: []mail.TransportOption{
//			emailit.Template{
//				ID:        "welcome_email",
//				Variables: map[string]any{"name": "Taylor"},
//			},
//		},
//	}
type Template struct {
	// ID is the Emailit template alias or ID (e.g. "welcome_email" or "tem_...").
	ID string `json:"id"`
	// Variables supplies merge values for template substitution.
	Variables map[string]any `json:"variables,omitempty"`
}

// TransportOption returns "emailit.template" so [Template] implements
// [mail.TransportOption].
func (Template) TransportOption() string { return "emailit.template" }

// ScheduledAt schedules delivery of an email through Emailit.
//
// At accepts an ISO-8601 timestamp (e.g. "2026-12-20T09:00:00Z"), a Unix
// timestamp string, or a natural-language expression supported by Emailit
// (e.g. "in 2 hours").
type ScheduledAt struct {
	// At is passed directly to Emailit's scheduled_at field.
	At string `json:"at"`
}

// TransportOption returns "emailit.scheduled_at" so [ScheduledAt] implements
// [mail.TransportOption].
func (ScheduledAt) TransportOption() string { return "emailit.scheduled_at" }

// Tracking overrides open/load and link-click tracking for a single email sent
// through Emailit.
type Tracking struct {
	// Loads overrides open/load tracking when non-nil.
	Loads *bool `json:"loads,omitempty"`
	// Clicks overrides link-click tracking when non-nil.
	Clicks *bool `json:"clicks,omitempty"`
}

// TransportOption returns "emailit.tracking" so [Tracking] implements
// [mail.TransportOption].
func (Tracking) TransportOption() string { return "emailit.tracking" }

// TrackingEnabled returns a [Tracking] option with both open and click tracking
// enabled.
func TrackingEnabled() Tracking {
	return Tracking{Loads: Bool(true), Clicks: Bool(true)}
}

// TrackingDisabled returns a [Tracking] option with both open and click
// tracking disabled.
func TrackingDisabled() Tracking {
	return Tracking{Loads: Bool(false), Clicks: Bool(false)}
}

// Bool returns a pointer to v, for setting [Tracking.Loads] or
// [Tracking.Clicks].
func Bool(v bool) *bool { return &v }

// Meta attaches arbitrary key-value string metadata (Emailit's meta field) to
// an email.
//
// Any tags set on [mail.Message.Tags] are also forwarded into meta; entries in
// Meta take precedence when keys collide.
type Meta struct {
	// Values holds the key-value string metadata pairs.
	Values map[string]string `json:"values,omitempty"`
}

// TransportOption returns "emailit.meta" so [Meta] implements
// [mail.TransportOption].
func (Meta) TransportOption() string { return "emailit.meta" }
