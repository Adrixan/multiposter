// Package social shares the private session store and HTTP boundary of the photo clients.
package social

import (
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

// Token matches whole messages only. Never return arbitrary server or exception text.
func Token(message string) string {
	s, ok := strings.CutPrefix(message, prefix)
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
