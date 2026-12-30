// Package social shares the private session store and HTTP boundary of the photo clients.
package social

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Failure string

const (
	Challenge           Failure = "challenge"
	UploadFailed        Failure = "upload_failed"
	DestinationConflict Failure = "destination_conflict"
	NoDestination       Failure = "no_destination"
	BadInput            Failure = "bad_input"
	BadLogin            Failure = "bad_login"
	TwoFactor           Failure = "two_factor"
	SignedOut           Failure = "signed_out"
	CodeInvalid         Failure = "code_invalid"
	ServerUnsupported   Failure = "server_unsupported"
	WebhookGone         Failure = "webhook_gone"
	CaptionTooLong      Failure = "caption_too_long"
	ImageRejected       Failure = "image_rejected"
	RateLimited         Failure = "rate_limited"
	Network             Failure = "network"
	Timeout             Failure = "timeout"
	Rejected            Failure = "rejected"
	Store               Failure = "store"
	RemoteLogoutFailed  Failure = "remote_logout_failed"
)

const prefix = "multiposter.social:"

func (e Failure) Error() string { return prefix + string(e) }

// Explained adds a short code to a Failure, for example "publish 404", so that one screenshot tells what went wrong.
type Explained struct {
	reason Failure
	detail string
}

func (e Explained) Error() string { return e.reason.Error() + ":" + e.detail }
func (e Explained) Unwrap() error { return e.reason }

// Codes only: step, HTTP status and the service's own error identifier. Never sentences, names or session values.
var details = regexp.MustCompile("^[a-z0-9_]{1,40}( [a-z0-9_]{1,40}){0,3}$")

// Explain attaches the parts that are codes. Other errors and errors with a detail stay as they are.
func Explain(err error, parts ...string) error {
	reason, ok := err.(Failure)
	if !ok {
		return err
	}
	var kept []string
	for _, part := range parts {
		if details.MatchString(part) {
			kept = append(kept, part)
		}
	}
	if detail := strings.Join(kept, " "); details.MatchString(detail) {
		return Explained{reason, detail}
	}
	return err
}

// Typed returns the Failure in err with its detail, or err itself.
func Typed(err error) error {
	var explained Explained
	if errors.As(err, &explained) {
		return explained
	}
	var reason Failure
	if errors.As(err, &reason) {
		return reason
	}
	return err
}

// Detail returns the code of an Explained message, or "".
func Detail(message string) string {
	s, _ := strings.CutPrefix(message, prefix)
	token, detail, _ := strings.Cut(s, ":")
	if Token(prefix+token) != "" && details.MatchString(detail) {
		return detail
	}
	return ""
}

// Token matches whole messages only. Never return arbitrary server or exception text.
func Token(message string) string {
	s, ok := strings.CutPrefix(message, prefix)
	if token, detail, explained := strings.Cut(s, ":"); explained && details.MatchString(detail) {
		s = token
	}
	if ok {
		switch Failure(s) {
		case Challenge, UploadFailed, DestinationConflict, NoDestination, BadInput, BadLogin, TwoFactor, SignedOut, CodeInvalid, ServerUnsupported, WebhookGone,
			CaptionTooLong, ImageRejected, RateLimited, Network, Timeout, Rejected, Store, RemoteLogoutFailed:
			return s
		}
	}
	return ""
}

type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
}

func Target(id, title string) Group { return Group{id, title, "group"} }

func ValidText(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func Credential(s string) bool {
	return ValidText(s) && strings.IndexFunc(s, unicode.IsSpace) < 0
}
