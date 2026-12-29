package whatsapp

import (
	"errors"
	"sync/atomic"

	"go.mau.fi/whatsmeow"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// Steps that whatsmeow reports only in its log, as events of a running pairing.
type (
	// authenticated: WhatsApp accepted the login; Connected follows after the prekey upload.
	authenticated struct{}
	// loginIgnored: WhatsApp accepted the login but whatsmeow ignored it, so Connected never comes.
	loginIgnored struct{}
	// exchangeFailed: the code was typed in, but the key exchange with the phone failed.
	exchangeFailed struct{ err error }
)

// pairLog is the whatsmeow logger. It writes nothing: log lines can hold phone numbers and keys. It only
// recognises a few constant format strings, whose steps have no event, and passes them to a running pairing.
type pairLog struct {
	sink atomic.Pointer[func(evt any)]
}

var _ waLog.Logger = (*pairLog)(nil)

func (l *pairLog) Sub(string) waLog.Logger { return l }

func (l *pairLog) Debugf(string, ...any) {}

func (l *pairLog) Infof(msg string, _ ...any) {
	if msg == logAuthenticated {
		l.emit(authenticated{})
	}
}

func (l *pairLog) Warnf(msg string, _ ...any) {
	if msg == logLoginIgnored {
		l.emit(loginIgnored{})
	}
}

func (l *pairLog) Errorf(msg string, args ...any) {
	if msg == logExchangeFailed {
		l.emit(exchangeFailed{firstError(args)})
	}
}

func (l *pairLog) emit(evt any) {
	if sink := l.sink.Load(); sink != nil {
		(*sink)(evt)
	}
}

func firstError(args []any) error {
	for _, arg := range args {
		if err, ok := arg.(error); ok {
			return err
		}
	}
	return errors.New("unknown")
}

// Format strings of whatsmeow; TestPairLogFormatsExistInWhatsmeow fails when an update changes one.
const (
	logAuthenticated  = "Successfully authenticated"
	logLoginIgnored   = "Received connect success without pairing, ignoring"
	logExchangeFailed = "Failed to handle code pair notification: %s"
)

// staleCode reports whether the phone answered with an older code than the current one; the current code
// stays valid then.
func staleCode(err error) bool {
	return err != nil && err.Error() == "pairing ref mismatch in code pair notification"
}

// pairErrorClass names why finishing the pairing on this device failed.
func pairErrorClass(err error) string {
	var (
		database *whatsmeow.PairDatabaseError
		protocol *whatsmeow.PairProtoError
	)
	switch {
	case errors.Is(err, whatsmeow.ErrPairInvalidDeviceIdentityHMAC):
		return "identity check"
	case errors.Is(err, whatsmeow.ErrPairInvalidDeviceSignature):
		return "signature check"
	case errors.As(err, &database):
		return "local store"
	case errors.As(err, &protocol):
		return "unexpected data"
	default:
		return errorClass(err)
	}
}

// pairErrorReason tells a broken store and a lost connection from a pairing that failed the checks.
func pairErrorReason(err error) string {
	var (
		database *whatsmeow.PairDatabaseError
		protocol *whatsmeow.PairProtoError
	)
	switch {
	case errors.As(err, &database):
		return ReasonStore
	case errors.As(err, &protocol), errors.Is(err, whatsmeow.ErrPairInvalidDeviceIdentityHMAC),
		errors.Is(err, whatsmeow.ErrPairInvalidDeviceSignature), errors.Is(err, whatsmeow.ErrPairRejectedLocally):
		return ReasonRejected
	default:
		return ReasonDisconnected // the confirmation could not be sent
	}
}
