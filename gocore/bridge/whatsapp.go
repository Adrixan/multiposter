package bridge

import (
	"context"
	"strings"

	"github.com/Adrixan/multiposter/gocore/whatsapp"
)

// whatsappAPI is the part of whatsapp.Client the bridge uses; tests replace it with a fake.
type whatsappAPI interface {
	Linked() bool
	PairCode(ctx context.Context, phone string) (string, error)
	RefreshPairCode(ctx context.Context) (string, error)
	WaitPaired(ctx context.Context) error
	Diagnosis() string
	Groups(ctx context.Context) ([]whatsapp.Group, error)
	SendPhoto(ctx context.Context, id, path, caption string) error
	LogOut(ctx context.Context) error
	Close() error
}

// WhatsApp wraps a WhatsApp linked-device client for the app.
type WhatsApp struct {
	api whatsappAPI
	r   *runner
}

// NewWhatsApp opens (or creates) the store at dbPath in app storage. deviceName is shown under Linked
// devices. It does not connect.
func NewWhatsApp(dbPath, deviceName string) (*WhatsApp, error) {
	r := newRunner()
	var c *whatsapp.Client
	err := r.run(listTimeout, func(ctx context.Context) error {
		var err error
		c, err = whatsapp.New(ctx, whatsapp.Config{DBPath: dbPath, DeviceName: deviceName})
		return err
	})
	if err != nil {
		r.close()
		return nil, err
	}
	return &WhatsApp{api: c, r: r}, nil
}

// Linked reports whether the store holds a paired device.
func (w *WhatsApp) Linked() bool {
	var ok bool
	_ = w.r.run(listTimeout, func(context.Context) error {
		ok = w.api.Linked()
		return nil
	})
	return ok
}

// PairCode connects and returns the 8-character code the user types under WhatsApp > Linked devices >
// Link with phone number. phone is digits with country code, no plus sign. Call WaitPaired next.
func (w *WhatsApp) PairCode(phone string) (string, error) {
	var code string
	err := w.r.run(loginTimeout, func(ctx context.Context) error {
		var err error
		code, err = w.api.PairCode(ctx, phone)
		return err
	})
	return code, err
}

// RefreshPairCode returns a new code after WaitPaired failed with the reason "refresh". Call WaitPaired again.
func (w *WhatsApp) RefreshPairCode() (string, error) {
	var code string
	err := w.r.run(loginTimeout, func(ctx context.Context) error {
		var err error
		code, err = w.api.RefreshPairCode(ctx)
		return err
	})
	return code, err
}

// WaitPaired blocks until the pairing succeeded or failed, at most six minutes; Close ends it early.
// WhatsAppLinkFailure names the reason of a failure, Diagnosis its details.
func (w *WhatsApp) WaitPaired() error {
	return w.r.run(pairTimeout, func(ctx context.Context) error { return w.api.WaitPaired(ctx) })
}

// Diagnosis describes the last linking attempt without phone number, code, key or JID; empty without one.
// It does not wait for a running call.
func (w *WhatsApp) Diagnosis() string { return w.api.Diagnosis() }

// WhatsAppLinkFailure returns the reason of a failed PairCode, RefreshPairCode or WaitPaired from its
// message (see the Reason constants of package whatsapp), empty for other errors.
func WhatsAppLinkFailure(message string) string { return whatsapp.LinkFailureReason(message) }

// GroupsJSON returns the groups and contact chats the account can post to as a JSON array of
// {"id","title","kind"} (kind is "group" or "chat").
func (w *WhatsApp) GroupsJSON() (string, error) {
	var groups []whatsapp.Group
	err := w.r.run(listTimeout, func(ctx context.Context) error {
		var err error
		groups, err = w.api.Groups(ctx)
		return err
	})
	if err != nil {
		return "", err
	}
	return groupsJSON(groups)
}

// SendPhoto posts the JPEG at path with caption to the group JID id.
func (w *WhatsApp) SendPhoto(id, path, caption string) error {
	return w.r.run(sendTimeout, func(ctx context.Context) error { return w.api.SendPhoto(ctx, id, path, caption) })
}

// LogOut unlinks the device on WhatsApp's side and deletes the store. The
// local store is gone even when it fails with a message for which
// IsRemoteLogoutFailed is true; create a new WhatsApp object to link again.
func (w *WhatsApp) LogOut() error {
	return w.r.run(loginTimeout, func(ctx context.Context) error { return w.api.LogOut(ctx) })
}

// Close cancels a running call and releases the store; the object is unusable afterwards.
func (w *WhatsApp) Close() error {
	w.r.close()
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	return w.api.Close()
}

// IsNotLinked reports whether a message from a failed call means no device is paired.
func IsNotLinked(message string) bool {
	return strings.Contains(message, whatsapp.ErrNotLinked.Error())
}

// IsRemoteLogoutFailed reports whether LogOut removed the local session but
// could not reach WhatsApp; the user removes the device in WhatsApp under
// Linked devices.
func IsRemoteLogoutFailed(message string) bool {
	return strings.Contains(message, whatsapp.ErrRemoteLogoutFailed.Error())
}
