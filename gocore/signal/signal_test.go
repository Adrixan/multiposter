package signal

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/store"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
)

// fakeAPI replaces the signalmeow backend; nothing here touches the network or a real account.
type fakeAPI struct {
	dev        *store.Device
	devErr     error
	provFunc   func(ctx context.Context, name string) chan signalmeow.ProvisioningResponse
	conn       *fakeConn
	connectErr error
	closed     bool
	provCalls  int
	provName   string
}

func (f *fakeAPI) Provision(ctx context.Context, name string) chan signalmeow.ProvisioningResponse {
	f.provCalls++
	f.provName = name
	return f.provFunc(ctx, name)
}

func (f *fakeAPI) Device(context.Context) (*store.Device, error) { return f.dev, f.devErr }

func (f *fakeAPI) Connect(context.Context, *store.Device) (meowConn, error) {
	if f.connectErr != nil {
		return nil, f.connectErr
	}
	return f.conn, nil
}

func (f *fakeAPI) Close() error { f.closed = true; return nil }

type fakeConn struct {
	syncErr    error
	ids        []types.GroupIdentifier
	groups     map[types.GroupIdentifier]*signalmeow.Group
	groupErrs  map[types.GroupIdentifier]error
	contacts   []*types.Recipient
	ownName    string
	uploadErr  error
	uploads    [][]byte
	groupRes   *signalmeow.GroupMessageSendResult
	sendErr    error
	contactRes signalmeow.SendMessageResult
	unlinkErr  error
	lost       bool
	closed     bool
	sent       []*signalpb.Content
	sentTo     []libsignalgo.ServiceID
	sentGroups []types.GroupIdentifier
}

func (f *fakeConn) SyncStorage(context.Context) error { return f.syncErr }
func (f *fakeConn) GroupIDs(context.Context) ([]types.GroupIdentifier, error) {
	return f.ids, nil
}
func (f *fakeConn) Group(_ context.Context, gid types.GroupIdentifier) (*signalmeow.Group, error) {
	if err := f.groupErrs[gid]; err != nil {
		return nil, err
	}
	if g := f.groups[gid]; g != nil {
		return g, nil
	}
	return nil, signalmeow.NotFoundError
}
func (f *fakeConn) Contacts(context.Context) ([]*types.Recipient, error) { return f.contacts, nil }
func (f *fakeConn) OwnName(context.Context) string                       { return f.ownName }
func (f *fakeConn) Upload(_ context.Context, body []byte) (*signalpb.AttachmentPointer, error) {
	if f.uploadErr != nil {
		return nil, f.uploadErr
	}
	f.uploads = append(f.uploads, body)
	return &signalpb.AttachmentPointer{}, nil
}
func (f *fakeConn) SendGroup(_ context.Context, gid types.GroupIdentifier, content *signalpb.Content) (*signalmeow.GroupMessageSendResult, error) {
	f.sent = append(f.sent, content)
	f.sentGroups = append(f.sentGroups, gid)
	return f.groupRes, f.sendErr
}
func (f *fakeConn) SendContact(_ context.Context, to libsignalgo.ServiceID, content *signalpb.Content) signalmeow.SendMessageResult {
	f.sent = append(f.sent, content)
	f.sentTo = append(f.sentTo, to)
	return f.contactRes
}
func (f *fakeConn) Unlink(context.Context) error { return f.unlinkErr }
func (f *fakeConn) Lost() bool                   { return f.lost }
func (f *fakeConn) Close() error                 { f.closed = true; return nil }

func withFakeAPI(t *testing.T, api meowAPI) {
	t.Helper()
	old := newMeow
	newMeow = func(context.Context, Config) (meowAPI, error) { return api, nil }
	t.Cleanup(func() { newMeow = old })
}

func newTestClient(t *testing.T, api meowAPI) *Client {
	t.Helper()
	withFakeAPI(t, api)
	c, err := New(context.Background(), Config{DBPath: filepath.Join(t.TempDir(), "signal", "signal.db")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func linkedDevice() *store.Device {
	return &store.Device{DeviceData: store.DeviceData{ACI: uuid.New(), DeviceID: 2, Password: "secret"}}
}

func writeJPEG(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 3)), nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantFailure(t *testing.T, err error, want Failure) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error %v, want token %q", err, want)
	}
	if Token(err.Error()) != string(want) {
		t.Fatalf("token of %q is %q, want %q", err.Error(), Token(err.Error()), want)
	}
}

func TestNewStore(t *testing.T) {
	api := &fakeAPI{}
	withFakeAPI(t, api)
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "signal", "signal.db")
	c, err := New(context.Background(), Config{DBPath: dbPath})
	if err != nil {
		t.Fatal(err)
	}
	if c.cfg.DeviceName != "Multiposter" {
		t.Fatal("default device name")
	}
	fi, err := os.Stat(filepath.Dir(dbPath))
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatal("store directory not private")
	}
	if _, err := New(context.Background(), Config{}); !errors.Is(err, FailureBadInput) {
		t.Fatal("empty path")
	}
	shared := filepath.Join(dir, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o755); err != nil { // umask may have masked the mode
		t.Fatal(err)
	}
	if _, err := New(context.Background(), Config{DBPath: filepath.Join(shared, "signal.db")}); !errors.Is(err, FailureStore) {
		t.Fatal("shared directory accepted")
	}
}

func TestLinked(t *testing.T) {
	for _, tc := range []struct {
		name string
		dev  *store.Device
		err  error
		want bool
		fail Failure
	}{
		{name: "empty", want: false},
		{name: "linked", dev: linkedDevice(), want: true},
		{name: "half", dev: &store.Device{DeviceData: store.DeviceData{ACI: uuid.New(), DeviceID: 2}}, want: false},
		{name: "damaged", err: errors.New("file is not a database"), fail: FailureStore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, &fakeAPI{dev: tc.dev, devErr: tc.err})
			ok, err := c.Linked()
			if tc.fail != "" {
				wantFailure(t, err, tc.fail)
			} else if err != nil || ok != tc.want {
				t.Fatalf("Linked() = %v, %v", ok, err)
			}
		})
	}
}

func TestGroups(t *testing.T) {
	own := uuid.New()
	dev := &store.Device{DeviceData: store.DeviceData{ACI: own, DeviceID: 2, Password: "secret"}}
	member := func(role signalmeow.GroupMemberRole) []*signalmeow.GroupMember {
		return []*signalmeow.GroupMember{{ACI: own, Role: role}}
	}
	gid := func(s string) types.GroupIdentifier { return types.GroupIdentifier(s) }
	conn := &fakeConn{
		ids: []types.GroupIdentifier{gid("normal"), gid("announce"), gid("admin"), gid("terminated"), gid("left"), gid("gone"), gid("nokey")},
		groups: map[types.GroupIdentifier]*signalmeow.Group{
			"normal":     {Title: "Beta"},
			"announce":   {Title: "Announce", AnnouncementsOnly: true, Members: member(signalmeow.GroupMember_DEFAULT)},
			"admin":      {Title: "Alpha", AnnouncementsOnly: true, Members: member(signalmeow.GroupMember_ADMINISTRATOR)},
			"terminated": {Title: "Terminated", Terminated: true},
		},
		groupErrs: map[types.GroupIdentifier]error{
			"left":  signalmeow.AuthorizationFailedError,
			"gone":  signalmeow.NotFoundError,
			"nokey": signalmeow.ErrGroupMasterKeyNotFound,
		},
		contacts: []*types.Recipient{
			{ACI: uuid.New(), ContactName: "Clara"},
			{ACI: uuid.New(), Nickname: "Nick"},
			{ACI: uuid.New(), Profile: types.Profile{Name: "Profile"}},
			{ACI: uuid.New()},
			{ACI: uuid.New(), ContactName: "Blocked", Blocked: true},
			{ACI: own, ContactName: "Self"},
			{ContactName: "No ACI"},
		},
		ownName: "Owner",
	}
	c := newTestClient(t, &fakeAPI{dev: dev, conn: conn})
	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Group{
		{ID: "admin", Title: "Alpha", Kind: KindGroup},
		{ID: "normal", Title: "Beta", Kind: KindGroup},
		{ID: conn.contacts[0].ACI.String(), Title: "Clara", Kind: KindChat},
		{ID: conn.contacts[1].ACI.String(), Title: "Nick", Kind: KindChat},
		{ID: own.String(), Title: "Owner", Kind: KindChat},
		{ID: conn.contacts[2].ACI.String(), Title: "Profile", Kind: KindChat},
	}
	if len(groups) != len(want) {
		t.Fatalf("groups %+v", groups)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Fatalf("group %d = %+v, want %+v", i, groups[i], want[i])
		}
	}
	if !conn.closed {
		t.Fatal("connection not closed")
	}
}

func TestGroupsFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		api  *fakeAPI
		want Failure
	}{
		{name: "not linked", api: &fakeAPI{}, want: FailureNotLinked},
		{name: "damaged", api: &fakeAPI{devErr: errors.New("bad db")}, want: FailureStore},
		{name: "connect", api: &fakeAPI{dev: linkedDevice(), connectErr: errors.New("dial")}, want: FailureNetwork},
		{name: "gone", api: &fakeAPI{dev: linkedDevice(), connectErr: errDeviceGone}, want: FailureNotLinked},
		{name: "sync", api: &fakeAPI{dev: linkedDevice(), conn: &fakeConn{syncErr: errors.New("storage")}}, want: FailureNetwork},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, tc.api)
			_, err := c.Groups(context.Background())
			wantFailure(t, err, tc.want)
		})
	}
}

func TestSendPhotoGroup(t *testing.T) {
	dev := linkedDevice()
	gid := types.GroupIdentifier("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	conn := &fakeConn{groups: map[types.GroupIdentifier]*signalmeow.Group{
		gid: {DisappearingMessagesDuration: 30},
	}, groupRes: &signalmeow.GroupMessageSendResult{SuccessfullySentTo: []signalmeow.SuccessfulSendResult{{}}}}
	c := newTestClient(t, &fakeAPI{dev: dev, conn: conn})
	path := writeJPEG(t)
	if err := c.SendPhoto(context.Background(), string(gid), path, "Guten Morgen!"); err != nil {
		t.Fatal(err)
	}
	if len(conn.uploads) != 1 {
		t.Fatal("upload count")
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(conn.uploads[0], data) {
		t.Fatal("uploaded bytes")
	}
	dm := conn.sent[0].GetDataMessage()
	if dm.GetBody() != "Guten Morgen!" || dm.GetExpireTimer() != 30 || dm.GetTimestamp() == 0 {
		t.Fatalf("data message %+v", dm)
	}
	att := dm.GetAttachments()[0]
	if att.GetContentType() != "image/jpeg" || att.GetWidth() != 2 || att.GetHeight() != 3 {
		t.Fatalf("attachment %+v", att)
	}
	if conn.sentGroups[0] != gid || !conn.closed {
		t.Fatal("target or close")
	}
}

func TestSendPhotoLongCaption(t *testing.T) {
	gid := types.GroupIdentifier("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for _, tc := range []struct {
		name    string
		caption string
		inline  bool
	}{
		{name: "at limit", caption: string(bytes.Repeat([]byte("a"), maxInlineBodyBytes)), inline: true},
		{name: "over limit", caption: string(bytes.Repeat([]byte("ä"), maxInlineBodyBytes/2+1)), inline: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConn{groups: map[types.GroupIdentifier]*signalmeow.Group{gid: {}},
				groupRes: &signalmeow.GroupMessageSendResult{SuccessfullySentTo: []signalmeow.SuccessfulSendResult{{}}}}
			c := newTestClient(t, &fakeAPI{dev: linkedDevice(), conn: conn})
			if err := c.SendPhoto(context.Background(), string(gid), writeJPEG(t), tc.caption); err != nil {
				t.Fatal(err)
			}
			dm := conn.sent[0].GetDataMessage()
			if tc.inline {
				if dm.GetBody() != tc.caption || len(dm.GetAttachments()) != 1 {
					t.Fatal("inline body")
				}
				return
			}
			if dm.Body != nil || len(dm.GetAttachments()) != 2 || len(conn.uploads) != 2 {
				t.Fatal("long message attachments")
			}
			text := dm.GetAttachments()[1]
			if text.GetContentType() != "text/plain" || text.GetFileName() != "long-message.txt" || string(conn.uploads[1]) != tc.caption {
				t.Fatalf("text attachment %+v", text)
			}
		})
	}
}

func TestSendPhotoOutcomes(t *testing.T) {
	gid := types.GroupIdentifier("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	ok := signalmeow.SuccessfulSendResult{Recipient: libsignalgo.NewACIServiceID(uuid.New())}
	bad := signalmeow.FailedSendResult{Recipient: libsignalgo.NewACIServiceID(uuid.New()), Error: errors.New("404")}
	for _, tc := range []struct {
		name     string
		res      *signalmeow.GroupMessageSendResult
		sendErr  error
		lost     bool
		cancel   bool
		deadline bool
		want     Failure
	}{
		{name: "success", res: &signalmeow.GroupMessageSendResult{SuccessfullySentTo: []signalmeow.SuccessfulSendResult{ok}}},
		{name: "self only", res: &signalmeow.GroupMessageSendResult{}},
		{name: "partial", res: &signalmeow.GroupMessageSendResult{SuccessfullySentTo: []signalmeow.SuccessfulSendResult{ok}, FailedToSendTo: []signalmeow.FailedSendResult{bad}}, want: FailurePartial},
		{name: "nobody", res: &signalmeow.GroupMessageSendResult{FailedToSendTo: []signalmeow.FailedSendResult{bad}}, want: FailureSend},
		{name: "no result", want: FailureSend},
		{name: "refused", sendErr: errors.New("failed to send to any group members"), want: FailureSend},
		{name: "lost", sendErr: errors.New("websocket closed"), lost: true, want: FailureMaybeDelivered},
		{name: "canceled mid-send", sendErr: errors.New("context canceled"), cancel: true, want: FailureMaybeDelivered},
		{name: "deadline mid-send", sendErr: errors.New("timeout"), deadline: true, want: FailureMaybeDelivered},
		{name: "partial with error", res: &signalmeow.GroupMessageSendResult{SuccessfullySentTo: []signalmeow.SuccessfulSendResult{ok}}, sendErr: errors.New("late failure"), want: FailurePartial},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConn{groups: map[types.GroupIdentifier]*signalmeow.Group{gid: {}}, groupRes: tc.res, sendErr: tc.sendErr, lost: tc.lost}
			c := newTestClient(t, &fakeAPI{dev: linkedDevice(), conn: conn})
			ctx := context.Background()
			if tc.cancel {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if tc.deadline {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Nanosecond)
				defer cancel()
				time.Sleep(time.Millisecond)
			}
			err := c.SendPhoto(ctx, string(gid), writeJPEG(t), "caption")
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantFailure(t, err, tc.want)
		})
	}
}

func TestSendPhotoContact(t *testing.T) {
	aci := uuid.New()
	for _, tc := range []struct {
		name string
		res  signalmeow.SendMessageResult
		lost bool
		want Failure
	}{
		{name: "success", res: signalmeow.SendMessageResult{WasSuccessful: true}},
		{name: "failed", res: signalmeow.SendMessageResult{WasSuccessful: false}, want: FailureSend},
		{name: "lost", res: signalmeow.SendMessageResult{WasSuccessful: false}, lost: true, want: FailureMaybeDelivered},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &fakeConn{contactRes: tc.res, lost: tc.lost}
			c := newTestClient(t, &fakeAPI{dev: linkedDevice(), conn: conn})
			err := c.SendPhoto(context.Background(), aci.String(), writeJPEG(t), "caption")
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				wantFailure(t, err, tc.want)
			}
			if len(conn.sentTo) != 1 || conn.sentTo[0] != libsignalgo.NewACIServiceID(aci) {
				t.Fatal("contact target")
			}
		})
	}
}

func TestSendPhotoBadInput(t *testing.T) {
	c := newTestClient(t, &fakeAPI{dev: linkedDevice(), conn: &fakeConn{}})
	path := writeJPEG(t)
	for _, tc := range []struct{ id, path string }{
		{id: "not-an-id", path: path},
		{id: uuid.New().String(), path: filepath.Join(t.TempDir(), "absent.jpg")},
		{id: uuid.New().String(), path: t.TempDir()},
	} {
		if err := c.SendPhoto(context.Background(), tc.id, tc.path, ""); !errors.Is(err, FailureBadInput) {
			t.Fatalf("input %q: %v", tc.id, err)
		}
	}
	big := filepath.Join(t.TempDir(), "big.jpg")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxPhotoBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := c.SendPhoto(context.Background(), uuid.New().String(), big, ""); !errors.Is(err, FailureBadInput) {
		t.Fatal("oversized photo")
	}
}

func TestLogOut(t *testing.T) {
	for _, tc := range []struct {
		name       string
		dev        *store.Device
		connectErr error
		unlinkErr  error
		want       Failure
	}{
		{name: "remote ok", dev: linkedDevice()},
		{name: "remote failed", dev: linkedDevice(), unlinkErr: errors.New("offline"), want: FailureRemoteLogoutFailed},
		{name: "connect failed", dev: linkedDevice(), connectErr: errors.New("dial"), want: FailureRemoteLogoutFailed},
		{name: "already gone", dev: linkedDevice(), connectErr: errDeviceGone},
		{name: "not linked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withFakeAPI(t, &fakeAPI{dev: tc.dev, connectErr: tc.connectErr, conn: &fakeConn{unlinkErr: tc.unlinkErr}})
			dir := t.TempDir()
			dbPath := filepath.Join(dir, "signal.db")
			for _, suffix := range []string{"", "-wal"} {
				if err := os.WriteFile(dbPath+suffix, []byte("session"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c, err := New(context.Background(), Config{DBPath: dbPath})
			if err != nil {
				t.Fatal(err)
			}
			err = c.LogOut(context.Background())
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				wantFailure(t, err, tc.want)
			}
			for _, suffix := range []string{"", "-wal"} {
				if _, err := os.Stat(dbPath + suffix); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("store survived logout")
				}
			}
		})
	}
}

func TestClose(t *testing.T) {
	api := &fakeAPI{dev: linkedDevice(), conn: &fakeConn{}}
	c := newTestClient(t, api)
	if err := c.Close(); err != nil || !api.closed {
		t.Fatal("close")
	}
	if _, err := c.Linked(); !errors.Is(err, FailureClosed) {
		t.Fatal("linked after close")
	}
	if _, err := c.Groups(context.Background()); !errors.Is(err, FailureClosed) {
		t.Fatal("groups after close")
	}
	if err := c.SendPhoto(context.Background(), uuid.New().String(), "x.jpg", ""); !errors.Is(err, FailureClosed) {
		t.Fatal("send after close")
	}
	if _, err := c.StartLink(context.Background()); !errors.Is(err, FailureClosed) {
		t.Fatal("link after close")
	}
}
