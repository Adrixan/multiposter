package whatsapp

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// fakeWA implements waClient without any network access.
type fakeWA struct {
	calls           []string
	connectCalls    int
	disconnectCalls int
	// loggedIn makes Connect log in at once, like a stored link that works.
	loggedIn   bool
	connectCtx context.Context
	connectErr error

	mu           sync.Mutex
	handlers     map[uint32]whatsmeow.EventHandler
	nextHandler  uint32
	handlerAdded chan whatsmeow.EventHandler
	// connectEvents are dispatched to the handlers during Connect, like whatsmeow's QR event.
	connectEvents []any

	pairPhone  string
	pairPushes []bool
	pairCode   string
	pairErr    error

	groups    []*types.GroupInfo
	groupsErr error

	appStateCalls int
	appStateName  appstate.WAPatchName
	appStateFull  bool
	appStateOnly  bool
	appStateErr   error
	// onFetchAppState runs inside FetchAppState, like the app-state sync filling the contact store.
	onFetchAppState func()

	uploadResp whatsmeow.UploadResponse
	uploadErr  error
	uploaded   []byte

	sentTo  types.JID
	sentMsg *waE2E.Message
	sendErr error

	logoutCalls int
	logoutErr   error
}

func newFakeWA() *fakeWA {
	return &fakeWA{
		handlers:     make(map[uint32]whatsmeow.EventHandler),
		handlerAdded: make(chan whatsmeow.EventHandler, 8),
	}
}

func (f *fakeWA) ConnectContext(ctx context.Context) error {
	f.mu.Lock()
	f.connectCtx = ctx
	f.calls = append(f.calls, "connect")
	f.connectCalls++
	f.mu.Unlock()
	if f.connectErr != nil {
		return f.connectErr
	}
	for _, evt := range f.connectEvents {
		f.dispatch(evt)
	}
	if f.loggedIn {
		f.dispatch(&events.Connected{})
	}
	return nil
}

func (f *fakeWA) Disconnect() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "disconnect")
	f.disconnectCalls++
}

func (f *fakeWA) disconnects() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.disconnectCalls
}

// dispatch sends evt to every registered handler, as whatsmeow's event loop does.
func (f *fakeWA) dispatch(evt any) {
	f.mu.Lock()
	hs := make([]whatsmeow.EventHandler, 0, len(f.handlers))
	for _, h := range f.handlers {
		hs = append(hs, h)
	}
	f.mu.Unlock()
	for _, h := range hs {
		h(evt)
	}
}

func (f *fakeWA) handlerCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.handlers)
}

func (f *fakeWA) PairPhone(ctx context.Context, phone string, showPushNotification bool, clientType whatsmeow.PairClientType, clientDisplayName string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "pair")
	f.pairPhone = phone
	f.pairPushes = append(f.pairPushes, showPushNotification)
	return f.pairCode, f.pairErr
}

func (f *fakeWA) GetJoinedGroups(ctx context.Context) ([]*types.GroupInfo, error) {
	return f.groups, f.groupsErr
}

func (f *fakeWA) FetchAppState(ctx context.Context, name appstate.WAPatchName, fullSync, onlyIfNotSynced bool) error {
	f.mu.Lock()
	f.calls = append(f.calls, "appstate")
	f.appStateCalls++
	f.appStateName, f.appStateFull, f.appStateOnly = name, fullSync, onlyIfNotSynced
	hook := f.onFetchAppState
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	return f.appStateErr
}

func (f *fakeWA) Upload(ctx context.Context, plaintext []byte, appInfo whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	f.uploaded = plaintext
	return f.uploadResp, f.uploadErr
}

func (f *fakeWA) SendMessage(ctx context.Context, to types.JID, message *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	f.sentTo = to
	f.sentMsg = message
	return whatsmeow.SendResponse{}, f.sendErr
}

func (f *fakeWA) Logout(ctx context.Context) error {
	f.logoutCalls++
	return f.logoutErr
}

func (f *fakeWA) AddEventHandler(handler whatsmeow.EventHandler) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextHandler++
	f.handlers[f.nextHandler] = handler
	select {
	case f.handlerAdded <- handler:
	default:
	}
	return f.nextHandler
}

func (f *fakeWA) RemoveEventHandler(id uint32) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.handlers, id)
	return true
}

// fakeContacts implements the read side of store.ContactStore; the embedded interface covers the rest.
type fakeContacts struct {
	store.ContactStore
	mu    sync.Mutex
	all   map[types.JID]types.ContactInfo
	err   error
	reads int
}

func (f *fakeContacts) GetAllContacts(ctx context.Context) (map[types.JID]types.ContactInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[types.JID]types.ContactInfo, len(f.all))
	for jid, info := range f.all {
		out[jid] = info
	}
	return out, nil
}

func (f *fakeContacts) set(all map[types.JID]types.ContactInfo) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.all = all
}

func testJID(user string) types.JID {
	return types.JID{User: user, Server: types.DefaultUserServer}
}

func groupJID(user string) types.JID {
	return types.JID{User: user, Server: types.GroupServer}
}

// pairWith hands out clients for the connections of a pairing in order; the last one repeats. The idle client
// between pairings has no connection.
func pairWith(clients ...*fakeWA) func(*store.Device, bool) waClient {
	next := 0
	return func(_ *store.Device, pairing bool) waClient {
		if !pairing {
			return newFakeWA()
		}
		fake := clients[min(next, len(clients)-1)]
		next++
		return fake
	}
}

// newTestClient builds a client around the fake; linked controls whether the store holds a device ID.
func newTestClient(t *testing.T, fake *fakeWA, linked bool) *Client {
	t.Helper()
	device := &store.Device{}
	if linked {
		jid := testJID("10000000000")
		device.ID = &jid
	}
	return &Client{
		cfg:    Config{DBPath: filepath.Join(t.TempDir(), "wa.db"), DeviceName: "Multiposter"},
		device: device,
		wa:     fake,
		log:    &pairLog{},
		newWA:  pairWith(fake),
	}
}

func writeJPEG(t *testing.T, path string, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestNewValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := New(ctx, Config{}); err == nil {
		t.Fatal("empty DBPath accepted")
	}
	missing := filepath.Join(t.TempDir(), "missing", "wa.db")
	if _, err := New(ctx, Config{DBPath: missing}); err == nil {
		t.Fatal("missing directory accepted")
	}
}

func TestNewCreatesStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wa.db")
	c, err := New(context.Background(), Config{DBPath: path})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()
	if c.cfg.DeviceName != "Multiposter" {
		t.Fatalf("default device name = %q, want Multiposter", c.cfg.DeviceName)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat store: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("store mode = %o, want 600", perm)
	}
	if c.Linked() {
		t.Fatal("fresh store reports linked")
	}
}

func TestNormalizePhone(t *testing.T) {
	valid := map[string]string{
		"+43 660 123 4567": "436601234567",
		"436601234567":     "436601234567",
		"43-660-123-4567":  "436601234567",
		"12345678":         "12345678",
		"123456789012345":  "123456789012345",
		"0043 660 1234567": "436601234567",
	}
	for in, want := range valid {
		got, err := normalizePhone(in)
		if err != nil || got != want {
			t.Errorf("normalizePhone(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "1234567", "1234567890123456", "+43 (660) 1234567", "43abc660123", "+43 660 123 4567x", "0660 1234567", "000660 1234567"} {
		if _, err := normalizePhone(in); err == nil {
			t.Errorf("normalizePhone(%q) accepted", in)
		}
	}
}

func TestGroupsFilterAndSort(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	own := testJID("10000000000")
	fake.groups = []*types.GroupInfo{
		{JID: groupJID("parent"), GroupName: types.GroupName{Name: "Community"}, GroupParent: types.GroupParent{IsParent: true}},
		{JID: groupJID("announce"), GroupName: types.GroupName{Name: "Announce"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: own}}},
		{JID: groupJID("admin"), GroupName: types.GroupName{Name: "beta"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: own, IsAdmin: true}}},
		{JID: groupJID("super"), GroupName: types.GroupName{Name: "Alpha"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: testJID("20000000000")}, {PhoneNumber: own, IsSuperAdmin: true}}},
		{JID: groupJID("zeta"), GroupName: types.GroupName{Name: "alpha"}},
		{JID: groupJID("noname")},
	}
	c := newTestClient(t, fake, true)

	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	want := []Group{
		{ID: groupJID("super").String(), Title: "Alpha", Kind: KindGroup},
		{ID: groupJID("zeta").String(), Title: "alpha", Kind: KindGroup},
		{ID: groupJID("admin").String(), Title: "beta", Kind: KindGroup},
		{ID: groupJID("noname").String(), Title: "noname", Kind: KindGroup},
	}
	if len(groups) != len(want) {
		t.Fatalf("groups = %v, want %v", groups, want)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Fatalf("groups[%d] = %v, want %v", i, groups[i], want[i])
		}
	}
	if fake.connectCalls != 1 || fake.disconnectCalls != 1 {
		t.Fatalf("connects = %d, disconnects = %d; want 1, 1", fake.connectCalls, fake.disconnectCalls)
	}
}

func TestGroupsIncludesContactChats(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	fake.groups = []*types.GroupInfo{{JID: groupJID("zeta"), GroupName: types.GroupName{Name: "Zeta"}}}
	contacts := &fakeContacts{all: map[types.JID]types.ContactInfo{
		testJID("10000000000"): {Found: true, FullName: "Own"},
		testJID("20000000000"): {Found: true, FullName: "Anna Berger"},
		testJID("30000000000"): {Found: true, FirstName: "First"},
		testJID("40000000000"): {Found: true, PushName: "Push"},
		testJID("50000000000"): {Found: true, BusinessName: "Biz"},
		testJID("60000000000"): {Found: true},
		types.JID{User: "70000000000", Server: types.HiddenUserServer}: {Found: true, FullName: "Lid"},
	}}
	c := newTestClient(t, fake, true)
	c.device.Contacts = contacts

	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	want := []Group{
		{ID: testJID("20000000000").String(), Title: "Anna Berger", Kind: KindChat},
		{ID: testJID("50000000000").String(), Title: "Biz", Kind: KindChat},
		{ID: testJID("30000000000").String(), Title: "First", Kind: KindChat},
		{ID: testJID("40000000000").String(), Title: "Push", Kind: KindChat},
		{ID: groupJID("zeta").String(), Title: "Zeta", Kind: KindGroup},
	}
	if len(groups) != len(want) {
		t.Fatalf("groups = %v, want %v", groups, want)
	}
	for i := range want {
		if groups[i] != want[i] {
			t.Fatalf("groups[%d] = %v, want %v", i, groups[i], want[i])
		}
	}
	if fake.appStateCalls != 0 {
		t.Fatalf("app state fetched although contacts exist: %d", fake.appStateCalls)
	}
}

func TestGroupsFetchesAppStateWhenContactsEmpty(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	contacts := &fakeContacts{}
	fake.onFetchAppState = func() {
		contacts.set(map[types.JID]types.ContactInfo{testJID("20000000000"): {Found: true, FullName: "Anna Berger"}})
	}
	c := newTestClient(t, fake, true)
	c.device.Contacts = contacts

	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	if fake.appStateCalls != 1 || fake.appStateName != appstate.WAPatchCriticalUnblockLow || fake.appStateFull || !fake.appStateOnly {
		t.Fatalf("FetchAppState calls = %d, name = %s, full = %v, onlyIfNotSynced = %v",
			fake.appStateCalls, fake.appStateName, fake.appStateFull, fake.appStateOnly)
	}
	if len(groups) != 1 || groups[0] != (Group{ID: testJID("20000000000").String(), Title: "Anna Berger", Kind: KindChat}) {
		t.Fatalf("groups = %v", groups)
	}
}

func TestGroupsKeepsGroupsWhenAppStateFails(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	fake.groups = []*types.GroupInfo{{JID: groupJID("zeta"), GroupName: types.GroupName{Name: "Zeta"}}}
	fake.appStateErr = errors.New("rate limited")
	c := newTestClient(t, fake, true)
	c.device.Contacts = &fakeContacts{}

	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	if len(groups) != 1 || groups[0].Kind != KindGroup {
		t.Fatalf("groups = %v, want the group only", groups)
	}
}

func TestGroupsReportsBrokenContactStore(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	c := newTestClient(t, fake, true)
	c.device.Contacts = &fakeContacts{err: errors.New("store broken")}

	if _, err := c.Groups(context.Background()); !errors.Is(err, errGroups) {
		t.Fatalf("err = %v, want errGroups", err)
	}
}

func TestSendPhotoToContactJID(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	c := newTestClient(t, fake, true)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, path, 2, 3)

	if err := c.SendPhoto(context.Background(), testJID("20000000000").String(), path, "hi"); err != nil {
		t.Fatalf("SendPhoto: %v", err)
	}
	if fake.sentTo != testJID("20000000000") {
		t.Fatalf("sent to %v", fake.sentTo)
	}
}

func TestSendPhotoRejectsBeforeConnect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.jpg")
	writeJPEG(t, path, 2, 3)
	oversize := filepath.Join(dir, "big.jpg")
	f, err := os.Create(oversize)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxPhotoBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()

	cases := []struct {
		name    string
		id      string
		path    string
		caption string
	}{
		{"lid jid", types.JID{User: "10000000000", Server: types.HiddenUserServer}.String(), path, "hi"},
		{"broadcast jid", types.JID{User: "10000000000", Server: types.BroadcastServer}.String(), path, "hi"},
		{"invalid jid", "not a jid", path, "hi"},
		{"missing file", groupJID("g").String(), filepath.Join(dir, "missing.jpg"), "hi"},
		{"directory", groupJID("g").String(), dir, "hi"},
		{"oversize file", groupJID("g").String(), oversize, "hi"},
		{"long caption", groupJID("g").String(), path, strings.Repeat("ü", maxCaptionChars+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeWA()
			fake.loggedIn = true
			c := newTestClient(t, fake, true)
			if err := c.SendPhoto(context.Background(), tc.id, tc.path, tc.caption); err == nil {
				t.Fatal("accepted")
			}
			if fake.connectCalls != 0 {
				t.Fatal("connected despite invalid input")
			}
		})
	}
}

func TestSendPhotoBuildsMessage(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	fake.uploadResp = whatsmeow.UploadResponse{
		URL:           "https://example.invalid/media",
		DirectPath:    "/direct/path",
		MediaKey:      []byte("media-key"),
		FileEncSHA256: []byte("enc-sha"),
		FileSHA256:    []byte("sha"),
		FileLength:    1234,
	}
	c := newTestClient(t, fake, true)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	data := writeJPEG(t, path, 2, 3)

	if err := c.SendPhoto(context.Background(), groupJID("g").String(), path, "Guten Morgen!"); err != nil {
		t.Fatalf("SendPhoto: %v", err)
	}
	if !bytes.Equal(fake.uploaded, data) {
		t.Fatal("uploaded bytes differ from file")
	}
	if fake.sentTo != groupJID("g") {
		t.Fatalf("sent to %v", fake.sentTo)
	}
	img := fake.sentMsg.GetImageMessage()
	if img == nil {
		t.Fatal("no ImageMessage sent")
	}
	if img.GetCaption() != "Guten Morgen!" || img.GetMimetype() != "image/jpeg" {
		t.Fatalf("caption/mimetype = %q/%q", img.GetCaption(), img.GetMimetype())
	}
	if img.GetURL() != fake.uploadResp.URL || img.GetDirectPath() != fake.uploadResp.DirectPath {
		t.Fatal("URL/DirectPath not taken from upload response")
	}
	if !bytes.Equal(img.MediaKey, fake.uploadResp.MediaKey) ||
		!bytes.Equal(img.FileEncSHA256, fake.uploadResp.FileEncSHA256) ||
		!bytes.Equal(img.FileSHA256, fake.uploadResp.FileSHA256) ||
		img.GetFileLength() != fake.uploadResp.FileLength {
		t.Fatal("media fields not taken from upload response")
	}
	if img.GetWidth() != 2 || img.GetHeight() != 3 {
		t.Fatalf("dimensions = %dx%d, want 2x3", img.GetWidth(), img.GetHeight())
	}
	if fake.connectCalls != 1 || fake.disconnectCalls != 1 {
		t.Fatalf("connects = %d, disconnects = %d; want 1, 1", fake.connectCalls, fake.disconnectCalls)
	}
}

func TestSendPhotoMaxCaption(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	c := newTestClient(t, fake, true)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, path, 1, 1)
	if err := c.SendPhoto(context.Background(), groupJID("g").String(), path, strings.Repeat("ü", maxCaptionChars)); err != nil {
		t.Fatalf("caption of exactly %d chars rejected: %v", maxCaptionChars, err)
	}
}

func TestUnlinkedCalls(t *testing.T) {
	fake := newFakeWA()
	c := newTestClient(t, fake, false)
	path := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, path, 1, 1)

	if _, err := c.Groups(context.Background()); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("Groups err = %v, want ErrNotLinked", err)
	}
	if err := c.SendPhoto(context.Background(), groupJID("g").String(), path, "hi"); !errors.Is(err, ErrNotLinked) {
		t.Fatalf("SendPhoto err = %v, want ErrNotLinked", err)
	}
	if fake.connectCalls != 0 {
		t.Fatal("unlinked calls connected")
	}
}

func TestLogOutLinked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wa.db")
	c, err := New(context.Background(), Config{DBPath: path})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fake := newFakeWA()
	fake.loggedIn = true
	c.wa = fake
	jid := testJID("10000000000")
	c.device.ID = &jid
	for _, suffix := range []string{"-wal", "-shm", pendingSuffix, linkedSuffix} {
		if err := os.WriteFile(path+suffix, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := c.LogOut(context.Background()); err != nil {
		t.Fatalf("LogOut: %v", err)
	}
	if fake.logoutCalls != 1 || fake.connectCalls != 1 || fake.disconnectCalls != 1 {
		t.Fatalf("logout = %d, connects = %d, disconnects = %d; want 1, 1, 1", fake.logoutCalls, fake.connectCalls, fake.disconnectCalls)
	}
	for _, suffix := range []string{"", "-wal", "-shm", pendingSuffix, linkedSuffix} {
		if _, err := os.Stat(path + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("store file %q still present", suffix)
		}
	}
}

func TestLogOutUnlinked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wa.db")
	c, err := New(context.Background(), Config{DBPath: path})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fake := newFakeWA()
	c.wa = fake

	if err := c.LogOut(context.Background()); err != nil {
		t.Fatalf("LogOut: %v", err)
	}
	if fake.connectCalls != 0 || fake.logoutCalls != 0 {
		t.Fatal("unlinked LogOut connected or logged out")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("store file still present")
	}
}

func TestGroupsAdminMatchesDeviceSpecificOwnJID(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	ownLID := types.JID{User: "98765", Server: types.HiddenUserServer}
	fake.groups = []*types.GroupInfo{
		{JID: groupJID("phone"), GroupName: types.GroupName{Name: "By phone"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: testJID("10000000000"), IsAdmin: true}}},
		{JID: groupJID("lid"), GroupName: types.GroupName{Name: "By LID"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: ownLID, IsAdmin: true}}},
		{JID: groupJID("other"), GroupName: types.GroupName{Name: "Other admin"}, GroupAnnounce: types.GroupAnnounce{IsAnnounce: true},
			Participants: []types.GroupParticipant{{JID: testJID("20000000000"), IsAdmin: true}}},
	}
	c := newTestClient(t, fake, true)
	// The stored IDs carry the device part, participant lists do not.
	own := types.JID{User: "10000000000", Device: 12, Server: types.DefaultUserServer}
	c.device.ID = &own
	c.device.LID = types.JID{User: "98765", Device: 12, Server: types.HiddenUserServer}

	groups, err := c.Groups(context.Background())
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	if len(groups) != 2 || groups[0].Title != "By LID" || groups[1].Title != "By phone" {
		t.Fatalf("groups = %v, want By LID and By phone", groups)
	}
}

func TestErrorsDoNotLeakWhatsmeowDetails(t *testing.T) {
	leak := errors.New("failed for 4366012345678@s.whatsapp.net")
	path := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, path, 1, 1)
	for _, tc := range []struct {
		name string
		set  func(*fakeWA)
		call func(*Client) error
	}{
		{"connect", func(f *fakeWA) { f.connectErr = leak }, func(c *Client) error { _, err := c.Groups(context.Background()); return err }},
		{"groups", func(f *fakeWA) { f.groupsErr = leak }, func(c *Client) error { _, err := c.Groups(context.Background()); return err }},
		{"upload", func(f *fakeWA) { f.uploadErr = leak }, func(c *Client) error {
			return c.SendPhoto(context.Background(), groupJID("g").String(), path, "hi")
		}},
		{"send", func(f *fakeWA) { f.sendErr = leak }, func(c *Client) error {
			return c.SendPhoto(context.Background(), groupJID("g").String(), path, "hi")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeWA()
			fake.loggedIn = true
			tc.set(fake)
			err := tc.call(newTestClient(t, fake, true))
			if err == nil || strings.Contains(err.Error(), "4366012345678") {
				t.Fatalf("err = %v, want a generic error", err)
			}
		})
	}
}

func TestSendKeepsContextErrors(t *testing.T) {
	fake := newFakeWA()
	fake.loggedIn = true
	fake.sendErr = context.DeadlineExceeded
	path := filepath.Join(t.TempDir(), "photo.jpg")
	writeJPEG(t, path, 1, 1)
	err := newTestClient(t, fake, true).SendPhoto(context.Background(), groupJID("g").String(), path, "hi")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}

func TestConnectReportsRemoteUnlink(t *testing.T) {
	fake := newFakeWA()
	c := newTestClient(t, fake, true)
	done := make(chan error, 1)
	go func() { _, err := c.Groups(context.Background()); done <- err }()
	handler := <-fake.handlerAdded
	handler(&events.LoggedOut{})
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotLinked) {
			t.Fatalf("err = %v, want ErrNotLinked", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Groups did not return on LoggedOut")
	}
}

func TestLogOutDeletesStoreWhenRemoteLogoutFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wa.db")
	c, err := New(context.Background(), Config{DBPath: path})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	fake := newFakeWA()
	fake.loggedIn = true
	fake.logoutErr = errors.New("network down")
	c.wa = fake
	jid := testJID("10000000000")
	c.device.ID = &jid

	if err := c.LogOut(context.Background()); !errors.Is(err, ErrRemoteLogoutFailed) {
		t.Fatalf("LogOut err = %v, want ErrRemoteLogoutFailed", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("store file still present")
	}
	if c.Linked() {
		t.Fatal("still linked after LogOut")
	}
	if _, err := c.PairCode(context.Background(), "436601234567"); !errors.Is(err, errClosed) {
		t.Fatalf("PairCode after LogOut err = %v, want errClosed", err)
	}
}

func TestEnsureDeviceReplacesDeletedDevice(t *testing.T) {
	c, err := New(context.Background(), Config{DBPath: filepath.Join(t.TempDir(), "wa.db")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer c.Close()
	old := c.device
	old.Deleted = true
	if err := c.ensureDevice(); err != nil {
		t.Fatalf("ensureDevice: %v", err)
	}
	if c.device == old || c.device.Deleted || c.Linked() {
		t.Fatal("deleted device not replaced by a fresh one")
	}
}

func TestSendPhotoTellsCertainFailuresFromUnclearOnes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(path, []byte("jpeg"), 0o600); err != nil {
		t.Fatal(err)
	}
	lost := errors.New("connection lost")
	for name, tc := range map[string]struct {
		setup   func(*fakeWA)
		notSent bool
	}{
		"connect": {func(f *fakeWA) { f.connectErr = lost }, true},
		"upload":  {func(f *fakeWA) { f.uploadErr = context.DeadlineExceeded }, true},
		"send":    {func(f *fakeWA) { f.sendErr = lost }, false},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newFakeWA()
			fake.loggedIn = true
			tc.setup(fake)
			err := newTestClient(t, fake, true).SendPhoto(context.Background(), groupJID("g").String(), path, "hi")
			if err == nil || errors.Is(err, ErrNotSent) != tc.notSent {
				t.Fatalf("err = %v, want not sent %v", err, tc.notSent)
			}
		})
	}
}
