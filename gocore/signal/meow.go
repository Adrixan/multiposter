package signal

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
	"go.mau.fi/util/dbutil"
	_ "modernc.org/sqlite"
)

func init() {
	// Privacy: signalmeow logs through zerolog.Ctx; without this it could write library messages
	// (numbers, keys, paths) to stderr, which Android forwards to logcat.
	nop := zerolog.Nop()
	zerolog.DefaultContextLogger = &nop
}

// Timing of the storage sync; the receive loops acknowledge pending messages on their own.
const (
	// masterKeyWait bounds the wait for the storage master key that the phone sends in a sync message
	// right after linking, when provisioning did not carry it.
	masterKeyWait = 10 * time.Second
	// queueEmptyWait bounds the wait for the server's queue-empty notice after the storage fetch.
	queueEmptyWait = 2 * time.Second
)

// meow is the real signalmeow backend: one SQLite store per client.
type meow struct {
	db        *sql.DB
	container *store.Container
}

var _ meowAPI = (*meow)(nil)

func openMeow(ctx context.Context, cfg Config) (meowAPI, error) {
	raw, err := sql.Open("sqlite", "file:"+cfg.DBPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db, err := dbutil.NewWithDB(raw, "sqlite3")
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	container := store.NewStore(db, dbutil.NoopLogger)
	if err := container.Upgrade(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if err := os.Chmod(cfg.DBPath, 0o600); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return &meow{db: raw, container: container}, nil
}

func (m *meow) Provision(ctx context.Context, deviceName string) chan signalmeow.ProvisioningResponse {
	// No backup access: the app only sends, it never reads the account's message backup.
	return signalmeow.PerformProvisioning(ctx, m.container, deviceName, false)
}

func (m *meow) Device(ctx context.Context) (*store.Device, error) {
	devices, err := m.container.GetAllDevices(ctx)
	if err != nil {
		return nil, err
	}
	if len(devices) == 0 {
		return nil, nil
	}
	return devices[0], nil
}

func (m *meow) Close() error { return m.db.Close() }

// realConn is one connected session. The receive loops run for its lifetime; incoming messages are
// decrypted and acknowledged by the library, we only watch the connection state.
type realConn struct {
	cli        *signalmeow.Client
	db         *sql.DB
	cancel     context.CancelFunc
	connected  chan struct{}
	gone       chan struct{}
	queueEmpty chan struct{}
	statusDone chan struct{}
	lost       atomic.Bool
	closeOnce  sync.Once
}

var _ meowConn = (*realConn)(nil)

func (m *meow) Connect(ctx context.Context, dev *store.Device) (meowConn, error) {
	c := &realConn{
		db:         m.db,
		connected:  make(chan struct{}, 1),
		gone:       make(chan struct{}, 1),
		queueEmpty: make(chan struct{}, 1),
	}
	c.cli = signalmeow.NewClient(dev, zerolog.Nop(), func(evt events.SignalEvent) bool {
		switch evt.(type) {
		case *events.QueueEmpty:
			select {
			case c.queueEmpty <- struct{}{}:
			default:
			}
		case *events.LoggedOut:
			c.signalGone()
		}
		return true
	})
	loopCtx, cancel := context.WithCancel(ctx)
	statusCh, err := c.cli.StartReceiveLoops(loopCtx)
	if err != nil {
		cancel()
		return nil, err
	}
	c.cancel = cancel
	c.statusDone = make(chan struct{})
	go func() {
		defer close(c.statusDone)
		for st := range statusCh {
			switch st.Event {
			case signalmeow.SignalConnectionEventConnected:
				select {
				case c.connected <- struct{}{}:
				default:
				}
			case signalmeow.SignalConnectionEventLoggedOut:
				c.signalGone()
			case signalmeow.SignalConnectionEventDisconnected, signalmeow.SignalConnectionEventError,
				signalmeow.SignalConnectionEventFatalError:
				c.lost.Store(true)
			}
		}
	}()
	select {
	case <-c.connected:
		return c, nil
	case <-c.gone:
		_ = c.Close()
		return nil, errDeviceGone
	case <-c.statusDone:
		_ = c.Close()
		return nil, errors.New("signal: connection closed before login")
	case <-ctx.Done():
		_ = c.Close()
		return nil, ctx.Err()
	}
}

func (c *realConn) signalGone() {
	c.lost.Store(true)
	select {
	case c.gone <- struct{}{}:
	default:
	}
}

func (c *realConn) SyncStorage(ctx context.Context) error {
	if c.cli.Store.MasterKey == nil {
		deadline := time.Now().Add(masterKeyWait)
		for c.cli.Store.MasterKey == nil {
			if time.Now().After(deadline) {
				return errors.New("signal: storage key not received")
			}
			select {
			case <-time.After(200 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	// StorageSync processes the records but only logs failures; FetchStorage surfaces them. The double
	// fetch is the price of a typed error without exported processing.
	if _, err := c.cli.FetchStorage(ctx, c.cli.Store.MasterKey, 0, nil); err != nil {
		return err
	}
	c.cli.StorageSync(ctx)
	select {
	case <-c.queueEmpty:
	case <-time.After(queueEmptyWait):
	case <-ctx.Done():
		return ctx.Err()
	}
	return nil
}

func (c *realConn) GroupIDs(ctx context.Context) ([]types.GroupIdentifier, error) {
	// The store keeps one master key per group; signalmeow has no list call, so read the table directly.
	rows, err := c.db.QueryContext(ctx, `SELECT group_identifier FROM signalmeow_groups WHERE account_id=?`, c.cli.Store.ACI.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []types.GroupIdentifier
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, types.GroupIdentifier(id))
	}
	return ids, rows.Err()
}

func (c *realConn) Group(ctx context.Context, gid types.GroupIdentifier) (*signalmeow.Group, error) {
	g, _, err := c.cli.RetrieveGroupByID(ctx, gid, 0)
	return g, err
}

func (c *realConn) Contacts(ctx context.Context) ([]*types.Recipient, error) {
	return c.cli.Store.RecipientStore.LoadAllContacts(ctx)
}

// OwnName is the account's profile name from the storage service's account record, for Note to Self.
func (c *realConn) OwnName(ctx context.Context) string {
	record := c.cli.Store.AccountRecord
	if record == nil {
		return ""
	}
	return strings.TrimSpace(record.GetGivenName() + " " + record.GetFamilyName())
}

func (c *realConn) Upload(ctx context.Context, body []byte) (*signalpb.AttachmentPointer, error) {
	return c.cli.UploadAttachment(ctx, body)
}

func (c *realConn) SendGroup(ctx context.Context, gid types.GroupIdentifier, content *signalpb.Content) (*signalmeow.GroupMessageSendResult, error) {
	return c.cli.SendGroupMessage(ctx, gid, content)
}

func (c *realConn) SendContact(ctx context.Context, to libsignalgo.ServiceID, content *signalpb.Content) signalmeow.SendMessageResult {
	return c.cli.SendMessage(ctx, to, content)
}

func (c *realConn) Unlink(ctx context.Context) error { return c.cli.Unlink(ctx) }

func (c *realConn) Lost() bool { return c.lost.Load() }

func (c *realConn) Close() error {
	c.closeOnce.Do(func() {
		// The library may have stopped the loops itself (a fatal prekey error); then only cancel.
		if c.cli.AuthedWS != nil {
			_ = c.cli.StopReceiveLoops()
		} else if c.cancel != nil {
			c.cancel()
		}
		if c.statusDone != nil {
			<-c.statusDone
		}
	})
	return nil
}
