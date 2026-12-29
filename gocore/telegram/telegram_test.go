package telegram

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgmock"
	"github.com/stretchr/testify/require"
)

func testClient(mock tg.Invoker) *Client {
	return &Client{
		cfg: Config{APIID: 1, APIHash: strings.Repeat("a", 32)},
		run: func(ctx context.Context, fn func(context.Context, tg.Invoker) error) error {
			return fn(ctx, mock)
		},
	}
}

func TestNewValidatesConfigurationAndCreatesPrivateSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session")
	valid := Config{APIID: 1, APIHash: strings.Repeat("a", 32), SessionPath: path}

	for name, cfg := range map[string]Config{
		"api id":          {APIHash: valid.APIHash, SessionPath: path},
		"negative api id": {APIID: -1, APIHash: valid.APIHash, SessionPath: path},
		"hash length":     {APIID: 1, APIHash: strings.Repeat("a", 31), SessionPath: path},
		"hash too long":   {APIID: 1, APIHash: strings.Repeat("a", 33), SessionPath: path},
		"hash uppercase":  {APIID: 1, APIHash: strings.Repeat("A", 32), SessionPath: path},
		"hash characters": {APIID: 1, APIHash: strings.Repeat("g", 32), SessionPath: path},
		"empty path":      {APIID: 1, APIHash: valid.APIHash},
		"missing dir":     {APIID: 1, APIHash: valid.APIHash, SessionPath: filepath.Join(dir, "missing", "session")},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(cfg)
			require.Error(t, err)
		})
	}

	_, err := New(valid)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestNormalizeAndValidatePhone(t *testing.T) {
	got := normalizePhone(" +43 (123)-456 7890 ")
	require.Equal(t, "+431234567890", got)
	require.True(t, phonePattern.MatchString(got))
	for _, invalid := range []string{"", "+01234567", "+123456", "+1234567890123456", "+12x456789"} {
		require.False(t, phonePattern.MatchString(normalizePhone(invalid)), invalid)
	}
}

func TestRequestCodeRejectsInvalidPhoneWithoutRPC(t *testing.T) {
	called := false
	client := &Client{run: func(context.Context, func(context.Context, tg.Invoker) error) error {
		called = true
		return nil
	}}
	err := client.RequestCode(context.Background(), "+01234567")
	require.Error(t, err)
	require.False(t, called)
}

func TestRequestCodeNormalizesPhoneAndStoresCodeHash(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectFunc(func(body bin.Encoder) {
		request, ok := body.(*tg.AuthSendCodeRequest)
		require.True(t, ok)
		require.Equal(t, "+431234567890", request.PhoneNumber)
	}).ThenResult(&tg.AuthSentCode{
		Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "sent-code-hash",
	})
	client := testClient(mock)

	require.NoError(t, client.RequestCode(context.Background(), "+43 (123)-456 7890"))
	require.Equal(t, "+431234567890", client.phone)
	require.Equal(t, "sent-code-hash", client.codeHash)
}

func TestGroupIDRoundTrip(t *testing.T) {
	chat, err := parseGroupID("chat:123")
	require.NoError(t, err)
	require.Equal(t, int64(123), chat.(*tg.InputPeerChat).ChatID)

	channel, err := parseGroupID("channel:456:-789")
	require.NoError(t, err)
	require.Equal(t, &tg.InputPeerChannel{ChannelID: 456, AccessHash: -789}, channel.(*tg.InputPeerChannel))

	user, err := parseGroupID("user:7:-8")
	require.NoError(t, err)
	require.Equal(t, &tg.InputPeerUser{UserID: 7, AccessHash: -8}, user.(*tg.InputPeerUser))

	for _, invalid := range []string{"", "chat:0", "chat:-1", "channel:1", "channel:1:0", "channel:x:2", "user:1", "user:0:8", "user:7:0", "user:x:8"} {
		_, err := parseGroupID(invalid)
		require.Error(t, err, invalid)
	}
}

func TestGroupsFiltersAndSortsDialogs(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.UsersGetUsersRequest{
		ID: []tg.InputUserClass{&tg.InputUserSelf{}},
	}).ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 1, Self: true}}})
	mock.ExpectCall(&tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{}, Limit: 100,
	}).ThenResult(&tg.MessagesDialogsSlice{
		Count: 6,
		Dialogs: []tg.DialogClass{
			&tg.Dialog{Peer: &tg.PeerChat{ChatID: 11}, TopMessage: 101},
		},
		Messages: []tg.MessageClass{&tg.Message{
			ID: 101, Date: 1000, PeerID: &tg.PeerChat{ChatID: 11},
		}},
		Chats: []tg.ChatClass{
			&tg.Chat{ID: 11, Title: "zeta", Photo: &tg.ChatPhotoEmpty{}},
		},
	})
	mock.ExpectCall(&tg.MessagesGetDialogsRequest{
		OffsetID: 101, OffsetDate: 1000,
		OffsetPeer: &tg.InputPeerChat{ChatID: 11}, Limit: 100,
	}).ThenResult(&tg.MessagesDialogs{
		Chats: []tg.ChatClass{
			&tg.Chat{ID: 12, Title: "Left", Left: true, Photo: &tg.ChatPhotoEmpty{}},
			&tg.Chat{
				ID: 13, Title: "Muted", Photo: &tg.ChatPhotoEmpty{},
				DefaultBannedRights: tg.ChatBannedRights{SendMedia: true},
			},
			&tg.Channel{ID: 21, Title: "Alpha", AccessHash: 91, Megagroup: true, Photo: &tg.ChatPhotoEmpty{}},
			&tg.Channel{ID: 22, Title: "Broadcast", AccessHash: 92, Photo: &tg.ChatPhotoEmpty{}},
			adminChat(),
			&tg.Channel{
				ID: 23, Title: "No photos", AccessHash: 93, Megagroup: true, Photo: &tg.ChatPhotoEmpty{},
				DefaultBannedRights: tg.ChatBannedRights{SendPhotos: true},
			},
			&tg.Channel{
				ID: 24, Title: "Own supergroup", AccessHash: 94, Megagroup: true, Creator: true,
				Photo: &tg.ChatPhotoEmpty{}, DefaultBannedRights: tg.ChatBannedRights{SendMedia: true},
			},
		},
		Users: []tg.UserClass{&tg.User{ID: 31, FirstName: "Not a group"}},
	})

	groups, err := testClient(mock).Groups(context.Background())
	require.NoError(t, err)
	require.Equal(t, []Group{
		{ID: "chat:14", Title: "Admin chat", Kind: KindGroup},
		{ID: "channel:21:91", Title: "Alpha", Kind: KindGroup},
		{ID: "channel:24:94", Title: "Own supergroup", Kind: KindGroup},
		{ID: "chat:11", Title: "zeta", Kind: KindGroup},
	}, groups)
}

func TestGroupsIncludesOneToOneChats(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.UsersGetUsersRequest{
		ID: []tg.InputUserClass{&tg.InputUserSelf{}},
	}).ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 1, Self: true}}})
	mock.ExpectCall(&tg.MessagesGetDialogsRequest{
		OffsetPeer: &tg.InputPeerEmpty{}, Limit: 100,
	}).ThenResult(&tg.MessagesDialogs{
		Dialogs: []tg.DialogClass{
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 31}, TopMessage: 1},
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 32}, TopMessage: 2},
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 33}, TopMessage: 3},
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 34}, TopMessage: 4},
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 35}, TopMessage: 5},
			&tg.Dialog{Peer: &tg.PeerUser{UserID: 36}, TopMessage: 6},
			&tg.Dialog{Peer: &tg.PeerChat{ChatID: 11}, TopMessage: 8},
		},
		Chats: []tg.ChatClass{&tg.Chat{ID: 11, Title: "Gruppe", Photo: &tg.ChatPhotoEmpty{}}},
		Users: []tg.UserClass{
			&tg.User{ID: 31, FirstName: "Anna", LastName: "Berger", AccessHash: 91},
			&tg.User{ID: 32, FirstName: "Bot", Bot: true, AccessHash: 92},
			&tg.User{ID: 33, FirstName: "Deleted", Deleted: true, AccessHash: 93},
			&tg.User{ID: 1, FirstName: "Self", Self: true, AccessHash: 94},
			&tg.User{ID: 34, FirstName: "No hash"},
			&tg.User{ID: 35, Username: "handle", AccessHash: 95},
			&tg.User{ID: 36, AccessHash: 96},
			&tg.User{ID: 37, FirstName: "Referenced elsewhere", AccessHash: 97},
		},
	})

	groups, err := testClient(mock).Groups(context.Background())
	require.NoError(t, err)
	require.Equal(t, []Group{
		{ID: "user:36:96", Title: "36", Kind: KindChat},
		{ID: "user:31:91", Title: "Anna Berger", Kind: KindChat},
		{ID: "chat:11", Title: "Gruppe", Kind: KindGroup},
		{ID: "user:35:95", Title: "handle", Kind: KindChat},
	}, groups)
}

func TestSendPhotoToUserPeer(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.UsersGetUsersRequest{
		ID: []tg.InputUserClass{&tg.InputUserSelf{}},
	}).ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 1, Self: true}}})
	mock.ExpectFunc(func(body bin.Encoder) {
		_, ok := body.(*tg.UploadSaveFilePartRequest)
		require.True(t, ok)
	}).ThenTrue()
	mock.ExpectFunc(func(body bin.Encoder) {
		request, ok := body.(*tg.MessagesSendMediaRequest)
		require.True(t, ok)
		require.Equal(t, &tg.InputPeerUser{UserID: 7, AccessHash: -8}, request.Peer)
	}).ThenResult(&tg.Updates{})
	path := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(path, []byte("photo bytes"), 0600))

	require.NoError(t, testClient(mock).SendPhoto(context.Background(), "user:7:-8", path, "caption"))
}

// adminChat is a basic group whose members may not send media while the own
// account, an admin, still may.
func adminChat() *tg.Chat {
	chat := &tg.Chat{
		ID: 14, Title: "Admin chat", Photo: &tg.ChatPhotoEmpty{},
		DefaultBannedRights: tg.ChatBannedRights{SendMedia: true},
	}
	chat.SetAdminRights(tg.ChatAdminRights{PinMessages: true})
	return chat
}

func TestSendPhotoRejectsLongCaptionWithoutRPC(t *testing.T) {
	called := false
	client := &Client{run: func(context.Context, func(context.Context, tg.Invoker) error) error {
		called = true
		return nil
	}}
	err := client.SendPhoto(context.Background(), "chat:1", "not-read", strings.Repeat("x", 1025))
	require.Error(t, err)
	require.False(t, called)
}

func TestSendPhotoUploadsPhotoToChannelWithPlainCaption(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.UsersGetUsersRequest{
		ID: []tg.InputUserClass{&tg.InputUserSelf{}},
	}).ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 1, Self: true}}})
	mock.ExpectFunc(func(body bin.Encoder) {
		request, ok := body.(*tg.UploadSaveFilePartRequest)
		require.True(t, ok)
		require.NotEmpty(t, request.Bytes)
	}).ThenTrue()
	mock.ExpectFunc(func(body bin.Encoder) {
		request, ok := body.(*tg.MessagesSendMediaRequest)
		require.True(t, ok)
		require.Equal(t, "caption", request.Message)
		require.Equal(t, &tg.InputPeerChannel{ChannelID: 2, AccessHash: 3}, request.Peer)
		require.IsType(t, &tg.InputMediaUploadedPhoto{}, request.Media)
	}).ThenResult(&tg.Updates{})
	path := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(path, []byte("photo bytes"), 0600))

	require.NoError(t, testClient(mock).SendPhoto(context.Background(), "channel:2:3", path, "caption"))
}

func TestSignInMapsPasswordNeeded(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.AuthSignInRequest{
		PhoneNumber: "+12345678901", PhoneCodeHash: "hash", PhoneCode: "12345",
	}).ThenRPCErr(tgerr.New(400, "SESSION_PASSWORD_NEEDED"))
	client := testClient(mock)
	client.phone, client.codeHash = "+12345678901", "hash"

	require.True(t, errors.Is(client.SignIn(context.Background(), "12345"), ErrPasswordNeeded))
}

func TestSignInRequiresRequestCodeWithoutRPC(t *testing.T) {
	called := false
	client := &Client{run: func(context.Context, func(context.Context, tg.Invoker) error) error {
		called = true
		return nil
	}}

	require.Error(t, client.SignIn(context.Background(), "12345"))
	require.False(t, called)
}

func TestLogOutRemovesSessionWhenNotAuthorized(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.UsersGetUsersRequest{
		ID: []tg.InputUserClass{&tg.InputUserSelf{}},
	}).ThenRPCErr(tgerr.New(401, "AUTH_KEY_UNREGISTERED"))
	path := filepath.Join(t.TempDir(), "session")
	require.NoError(t, os.WriteFile(path, []byte("session"), 0600))
	client := testClient(mock)
	client.cfg.SessionPath = path

	require.NoError(t, client.LogOut(context.Background()))
	_, err := os.Stat(path)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestFloodWaitErrorMentionsSeconds(t *testing.T) {
	err := safeRPCError("send photo", tgerr.New(420, "FLOOD_WAIT_7"))
	require.ErrorIs(t, err, ErrTooManyTries)
	require.ErrorContains(t, err, "7 seconds")
}

func TestSafeRPCErrorMapsSignInReasonsWithoutSecrets(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"phone invalid", tgerr.New(400, "PHONE_NUMBER_INVALID"), ErrBadPhone},
		{"code invalid", tgerr.New(400, "PHONE_CODE_INVALID"), ErrCodeInvalid},
		{"code expired", tgerr.New(400, "PHONE_CODE_EXPIRED"), ErrCodeInvalid},
		{"code empty", tgerr.New(400, "PHONE_CODE_EMPTY"), ErrCodeInvalid},
		{"password rpc invalid", tgerr.New(400, "PASSWORD_HASH_INVALID"), ErrPasswordInvalid},
		{"password gotd sentinel", auth.ErrPasswordInvalid, ErrPasswordInvalid},
		{"flood wait", tgerr.New(420, "FLOOD_WAIT_12"), ErrTooManyTries},
		{"phone flood", tgerr.New(420, "PHONE_NUMBER_FLOOD"), ErrTooManyTries},
		{"password flood", tgerr.New(420, "PHONE_PASSWORD_FLOOD"), ErrTooManyTries},
		{"api id invalid", tgerr.New(400, "API_ID_INVALID"), ErrAppRejected},
		{"api id flood", tgerr.New(400, "API_ID_PUBLISHED_FLOOD"), ErrAppRejected},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := safeRPCError("sign in", tc.err)
			require.ErrorIs(t, err, tc.want)
			require.Contains(t, err.Error(), tc.want.Error())
		})
	}

	localErr := (&Client{run: func(context.Context, func(context.Context, tg.Invoker) error) error {
		return nil
	}}).RequestCode(context.Background(), "+0123")
	require.ErrorIs(t, localErr, ErrBadPhone)
	require.NotContains(t, localErr.Error(), "+0123")
}

func TestSignInRetryRetainsPhoneAndCodeHash(t *testing.T) {
	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.AuthSendCodeRequest{
		PhoneNumber: "+436601234567",
		APIID:       1,
		APIHash:     strings.Repeat("a", 32),
	}).ThenResult(&tg.AuthSentCode{
		Type: &tg.AuthSentCodeTypeApp{Length: 5}, PhoneCodeHash: "secret-code-hash",
	})
	mock.ExpectCall(&tg.AuthSignInRequest{
		PhoneNumber: "+436601234567", PhoneCodeHash: "secret-code-hash", PhoneCode: "00000",
	}).ThenRPCErr(tgerr.New(400, "PHONE_CODE_INVALID"))
	mock.ExpectCall(&tg.AuthSignInRequest{
		PhoneNumber: "+436601234567", PhoneCodeHash: "secret-code-hash", PhoneCode: "54321",
	}).ThenResult(&tg.AuthAuthorization{User: &tg.User{ID: 1}})

	client := testClient(mock)
	require.NoError(t, client.RequestCode(context.Background(), "+436601234567"))

	err := client.SignIn(context.Background(), "00000")
	require.ErrorIs(t, err, ErrCodeInvalid)
	require.NotContains(t, err.Error(), "+436601234567")
	require.NotContains(t, err.Error(), "00000")
	require.NotContains(t, err.Error(), "secret-code-hash")
	require.Equal(t, "+436601234567", client.phone)
	require.Equal(t, "secret-code-hash", client.codeHash)

	require.NoError(t, client.SignIn(context.Background(), "54321"))
	require.Empty(t, client.phone)
	require.Empty(t, client.codeHash)
}

func TestCheckPasswordRetryAfterWrongPassword(t *testing.T) {
	pBytes, err := hex.DecodeString(
		"C71CAEB9C6B1C9048E6C522F70F13F73980D40238E3E21C14934D037563D930F" +
			"48198A0AA7C14058229493D22530F4DBFA336F6E0AC925139543AED44CCE7C37" +
			"20FD51F69458705AC68CD4FE6B6B13ABDC9746512969328454F18FAF8C595F64" +
			"2477FE96BB2A941D5BCD1D4AC8CC49880708FA9B378E3C4F3A9060BEE67CF9A4" +
			"A4A695811051907E162753B56B0F6B410DBA74D8A84B2A14B3144E0EF1284754" +
			"FD17ED950D5965B4B9DD46582DB1178D169C6BC465B0D6FF9CA3928FEF5B9AE4" +
			"E418FC15E83EBEA0F87FA9FF5EED70050DED2849F47BF959D956850CE929851F" +
			"0D8115F635B105EE2E4E15D04B2454BF6F4FADF034B10403119CD8E3B92FCC5B",
	)
	require.NoError(t, err)
	algo := &tg.PasswordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow{
		Salt1: []byte{1, 2, 3, 4, 5, 6, 7, 8},
		Salt2: []byte{9, 10, 11, 12, 13, 14, 15, 16},
		G:     3,
		P:     pBytes,
	}
	srpB := make([]byte, len(pBytes))
	srpB[len(srpB)-1] = 2
	pwd := &tg.AccountPassword{
		HasPassword:   true,
		SRPID:         42,
		SRPB:          srpB,
		SecureRandom:  make([]byte, 32),
		NewAlgo:       algo,
		NewSecureAlgo: &tg.SecurePasswordKdfAlgoPBKDF2HMACSHA512iter100000{},
	}
	pwd.SetCurrentAlgo(algo)

	mock := tgmock.NewRequire(t)
	mock.ExpectCall(&tg.AuthSignInRequest{
		PhoneNumber: "+436601234567", PhoneCodeHash: "hash", PhoneCode: "12345",
	}).ThenRPCErr(tgerr.New(400, "SESSION_PASSWORD_NEEDED"))
	mock.ExpectCall(&tg.AccountGetPasswordRequest{}).ThenResult(pwd)
	mock.ExpectFunc(func(body bin.Encoder) {
		_, ok := body.(*tg.AuthCheckPasswordRequest)
		require.True(t, ok)
	}).ThenRPCErr(tgerr.New(400, "PASSWORD_HASH_INVALID"))
	mock.ExpectCall(&tg.AccountGetPasswordRequest{}).ThenResult(pwd)
	mock.ExpectFunc(func(body bin.Encoder) {
		_, ok := body.(*tg.AuthCheckPasswordRequest)
		require.True(t, ok)
	}).ThenResult(&tg.AuthAuthorization{User: &tg.User{ID: 1}})

	client := testClient(mock)
	client.phone, client.codeHash = "+436601234567", "hash"

	require.ErrorIs(t, client.SignIn(context.Background(), "12345"), ErrPasswordNeeded)
	require.Equal(t, "+436601234567", client.phone)
	require.Equal(t, "hash", client.codeHash)

	err = client.CheckPassword(context.Background(), "wrong-secret")
	require.ErrorIs(t, err, ErrPasswordInvalid)
	require.NotContains(t, err.Error(), "wrong-secret")
	require.Equal(t, "+436601234567", client.phone)
	require.Equal(t, "hash", client.codeHash)

	require.NoError(t, client.CheckPassword(context.Background(), "right-secret"))
	require.Empty(t, client.phone)
	require.Empty(t, client.codeHash)
}

func TestSendPhotoTellsCertainFailuresFromUnclearOnes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpg")
	require.NoError(t, os.WriteFile(path, []byte("photo bytes"), 0600))
	lost := errors.New("connection lost")
	for name, tc := range map[string]struct {
		uploadErr, postErr error
		notSent            bool
	}{
		"upload lost":         {uploadErr: lost, notSent: true},
		"refused by Telegram": {postErr: tgerr.New(403, "CHAT_WRITE_FORBIDDEN"), notSent: true},
		"rate limit":          {postErr: tgerr.New(420, "FLOOD_WAIT_7"), notSent: true},
		"server error":        {postErr: tgerr.New(500, "INTERNAL")},
		"answer lost":         {postErr: lost},
	} {
		t.Run(name, func(t *testing.T) {
			mock := tgmock.NewRequire(t)
			mock.ExpectCall(&tg.UsersGetUsersRequest{
				ID: []tg.InputUserClass{&tg.InputUserSelf{}},
			}).ThenResult(&tg.UserClassVector{Elems: []tg.UserClass{&tg.User{ID: 1, Self: true}}})
			upload := mock.ExpectFunc(func(body bin.Encoder) { require.IsType(t, &tg.UploadSaveFilePartRequest{}, body) })
			if tc.uploadErr != nil {
				upload.ThenErr(tc.uploadErr)
			} else {
				upload.ThenTrue()
				mock.ExpectFunc(func(body bin.Encoder) {
					require.IsType(t, &tg.MessagesSendMediaRequest{}, body)
				}).ThenErr(tc.postErr)
			}
			err := testClient(mock).SendPhoto(context.Background(), "channel:2:3", path, "caption")
			require.Error(t, err)
			require.Equal(t, tc.notSent, errors.Is(err, ErrNotSent), err)
		})
	}
}
