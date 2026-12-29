package myorg

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const (
	testPhone = "+12345678901"
	testCode  = " 012345 "
	testHash  = "0123456789abcdef0123456789abcdef"
	appPage   = `<html><head><title>App configuration</title></head><body>
		<span class="form-control input-xlarge uneditable-input"> <strong>12345</strong> </span>
		<span class="form-control input-xlarge uneditable-input"> ` + testHash + ` </span>
	</body></html>`
	newConfigPage = `<!DOCTYPE html><html><head><title>App configuration</title></head><body>
		<form id="app_edit_form">
			<input type="hidden" name="hash" value="edit-secret-hash">
			<div class="ro-field"><div class="k">Phone</div><div class="v"><span id="account_phone">+436601234567</span></div></div>
			<div class="creds">
				<div class="cred">
					<div class="k">App api_id</div>
					<div class="v"><span class="vv">12345</span></div>
				</div>
				<div class="cred">
					<div class="k">App api_hash</div>
					<div class="v spoiler masked" id="api_hash_value" data-value="` + testHash + `">
						<span class="vv">••••••••••••••••••••••••••••••••</span>
					</div>
					<button type="button" data-reveal="#api_hash_value">Show</button>
				</div>
			</div>
		</form>
	</body></html>`
	newCreatePage = `<!DOCTYPE html><html><head><title>Create new application</title></head><body>
		<form id="app_create_form" method="POST" action="/apps/create">
			<input type="hidden" name="hash" value="new-create-hash">
			<input type="hidden" name="csrf_extra" value="extra-token">
			<input id="app_title" name="app_title" type="text" value="">
			<input id="app_shortname" name="app_shortname" type="text" value="">
			<input id="app_url" name="app_url" type="text" value="">
			<input type="radio" name="app_platform" value="desktop">
			<input type="radio" name="app_platform" value="android" checked>
			<textarea id="app_desc" name="app_desc"></textarea>
		</form>
	</body></html>`
)

func TestRequestCodeNormalizesPhoneAndFetchesCredentials(t *testing.T) {
	var sendForm, loginForm url.Values
	var sendXRW, loginXRW string
	var logoutCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			sendXRW = r.Header.Get("X-Requested-With")
			sendForm = readForm(t, r)
			_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
		case "/auth/login":
			loginXRW = r.Header.Get("X-Requested-With")
			loginForm = readForm(t, r)
			http.SetCookie(w, &http.Cookie{Name: "stel_token", Value: "test-session", Path: "/"})
			_, _ = w.Write([]byte(" true \n"))
		case "/apps":
			cookie, err := r.Cookie("stel_token")
			if err != nil || cookie.Value != "test-session" {
				t.Errorf("apps request missing login cookie")
			}
			_, _ = w.Write([]byte(appPage))
		case "/auth/logout":
			logoutCalls++
			_, _ = w.Write([]byte("ignored"))
		default:
			t.Errorf("unexpected request path %q", r.URL.Path)
		}
	}))
	defer server.Close()

	client := newClient(server.URL, server.Client())
	if err := client.RequestCode(context.Background(), "+1 (234) 567-8901"); err != nil {
		t.Fatalf("RequestCode() error = %v", err)
	}
	credentials, err := client.Fetch(context.Background(), testCode)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	if credentials.APIID != 12345 || credentials.APIHash != testHash {
		t.Fatalf("Fetch() = %#v", credentials)
	}
	if sendXRW != "fetch" || loginXRW != "fetch" {
		t.Errorf("X-Requested-With headers = %q / %q, want fetch", sendXRW, loginXRW)
	}
	if sendForm.Get("phone") != testPhone {
		t.Errorf("send_password phone = %q", sendForm.Get("phone"))
	}
	if loginForm.Get("phone") != testPhone || loginForm.Get("random_hash") != "secret-random-hash" ||
		loginForm.Get("password") != "012345" {
		t.Errorf("login form = %v", loginForm)
	}
	if logoutCalls != 1 {
		t.Errorf("logout calls = %d, want 1", logoutCalls)
	}
	if client.phone != "" || client.randomHash != "" || client.loggedIn {
		t.Errorf("Fetch() retained request/login state")
	}
}

func TestRequestCodeRejectsBadPhonesWithoutRequest(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())

	for _, phone := range []string{"1234567890", "+01234567", "+12345", "+12345678901234567", "+12x345678"} {
		if err := client.RequestCode(context.Background(), phone); !errors.Is(err, ErrBadPhone) {
			t.Errorf("RequestCode(%q) error = %v, want ErrBadPhone", phone, err)
		}
	}
	if requests != 0 {
		t.Errorf("made %d requests for invalid phones", requests)
	}
}

func TestRequestCodeMapsServerErrors(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "too many tries text", status: http.StatusOK, body: "TOO MANY TRIES", wantErr: ErrTooManyTries},
		{name: "429", status: http.StatusTooManyRequests, body: "no details", wantErr: ErrTooManyTries},
		{name: "too many requests json", status: http.StatusBadRequest, body: `{"text":"Too many requests. Please try again later."}`, wantErr: ErrTooManyTries},
		{name: "bad phone json", status: http.StatusBadRequest, body: `{"text":"Invalid phone number","field":"phone"}`, wantErr: ErrBadPhone},
		{name: "unexpected 500", status: http.StatusInternalServerError, body: `<html><body>Oops</body></html>`, wantErr: ErrLayoutChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			client := newClient(server.URL, server.Client())
			err := client.RequestCode(context.Background(), testPhone)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("RequestCode() error = %v, want %v", err, test.wantErr)
			}
			assertDoesNotContain(t, err.Error(), testPhone, "Oops", "Invalid phone number", "Too many requests")
		})
	}
}

func TestLoginMaps2026AndOldResponses(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		body    string
		wantErr error
	}{
		{name: "old true", status: http.StatusOK, body: "true"},
		{name: "new empty 200", status: http.StatusOK, body: ""},
		{name: "new null 200", status: http.StatusOK, body: "null"},
		{name: "new empty object 200", status: http.StatusOK, body: "{}"},
		{name: "old invalid code", status: http.StatusOK, body: "Invalid confirmation code", wantErr: ErrCodeInvalid},
		{name: "new field password", status: http.StatusBadRequest, body: `{"text":"Wrong confirmation code","field":"password"}`, wantErr: ErrCodeInvalid},
		{name: "new field my_password", status: http.StatusBadRequest, body: `{"text":"Expired code","field":"my_password"}`, wantErr: ErrCodeInvalid},
		{name: "new field code", status: http.StatusUnprocessableEntity, body: `{"text":"Invalid code","field":"code"}`, wantErr: ErrCodeInvalid},
		{name: "rate limit 429", status: http.StatusTooManyRequests, body: `{"text":"Try again later"}`, wantErr: ErrTooManyTries},
		{name: "rate limit text", status: http.StatusBadRequest, body: `{"text":"Too many tries, try again later"}`, wantErr: ErrTooManyTries},
		{name: "html unexpected", status: http.StatusBadGateway, body: `<html><body>Gateway</body></html>`, wantErr: ErrLayoutChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/auth/send_password":
					_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
				case "/auth/login":
					w.WriteHeader(test.status)
					_, _ = w.Write([]byte(test.body))
				}
			}))
			defer server.Close()
			client := newClient(server.URL, server.Client())
			if err := client.RequestCode(context.Background(), testPhone); err != nil {
				t.Fatal(err)
			}
			err := client.Login(context.Background(), "secret-code")
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Login() error = %v, want %v", err, test.wantErr)
			}
			if err != nil {
				assertDoesNotContain(t, err.Error(), testPhone, "secret-code", "secret-random-hash", test.body)
			}
		})
	}
}

func TestFetchRequiresRequestAndRejectsWrongCode(t *testing.T) {
	var logins, logouts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
		case "/auth/login":
			logins++
			_, _ = w.Write([]byte("Invalid confirmation code"))
		case "/auth/logout":
			logouts++
		}
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())

	if _, err := client.Fetch(context.Background(), "secret-code"); !errors.Is(err, ErrNoCodeRequest) {
		t.Fatalf("Fetch() before RequestCode error = %v", err)
	}
	if err := client.RequestCode(context.Background(), testPhone); err != nil {
		t.Fatal(err)
	}
	_, err := client.Fetch(context.Background(), "secret-code")
	if !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("Fetch() error = %v, want ErrCodeInvalid", err)
	}
	assertDoesNotContain(t, err.Error(), testPhone, "secret-code", "secret-random-hash", testHash)
	if logins != 1 || logouts != 0 {
		t.Errorf("login/logout calls = %d/%d, want 1/0", logins, logouts)
	}
}

func TestSplitLoginKeepsSessionAcrossFailuresAndRetriesWithoutNewCode(t *testing.T) {
	var sendCalls, loginCalls, appsCalls, logoutCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			sendCalls++
			_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
		case "/auth/login":
			loginCalls++
			http.SetCookie(w, &http.Cookie{Name: "stel_token", Value: "session-cookie", Path: "/"})
			_, _ = w.Write([]byte("{}"))
		case "/apps":
			appsCalls++
			cookie, err := r.Cookie("stel_token")
			if err != nil || cookie.Value != "session-cookie" {
				t.Errorf("attempt %d missing session cookie", appsCalls)
			}
			if appsCalls == 1 {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`<html><body>Temporary error</body></html>`))
				return
			}
			_, _ = w.Write([]byte(newConfigPage))
		case "/auth/logout":
			logoutCalls++
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())

	if err := client.RequestCode(context.Background(), testPhone); err != nil {
		t.Fatal(err)
	}
	if err := client.Login(context.Background(), "123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
		t.Fatalf("first FetchApp() error = %v, want ErrLayoutChanged", err)
	}
	if logoutCalls != 0 {
		t.Fatalf("logout called on retryable failure (%d times)", logoutCalls)
	}
	if !client.loggedIn {
		t.Fatal("client dropped loggedIn state on failure")
	}

	creds, err := client.FetchApp(context.Background())
	if err != nil {
		t.Fatalf("second FetchApp() error = %v", err)
	}
	if creds.APIID != 12345 || creds.APIHash != testHash {
		t.Fatalf("FetchApp() = %#v", creds)
	}
	if sendCalls != 1 || loginCalls != 1 || appsCalls != 2 || logoutCalls != 1 {
		t.Errorf("calls send/login/apps/logout = %d/%d/%d/%d, want 1/1/2/1", sendCalls, loginCalls, appsCalls, logoutCalls)
	}
	if client.Diagnosis() != "" {
		t.Errorf("Diagnosis() not cleared after success: %q", client.Diagnosis())
	}
}

func TestNewLayoutCreateViaAppsNewAndLogoutOnCancel(t *testing.T) {
	var appGets, createPosts, logoutCalls int
	var createdForm url.Values
	shortnamePattern := regexp.MustCompile(`^multiposter[a-z0-9]{6}$`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			_, _ = w.Write([]byte(`{"random_hash":"request-hash"}`))
		case "/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "stel_token", Value: "sess", Path: "/"})
			_, _ = w.Write([]byte(""))
		case "/apps":
			appGets++
			if appGets == 1 {
				http.Redirect(w, r, "/apps/new", http.StatusFound)
				return
			}
			_, _ = w.Write([]byte(newConfigPage))
		case "/apps/new":
			_, _ = w.Write([]byte(newCreatePage))
		case "/apps/create":
			createPosts++
			createdForm = readForm(t, r)
			_, _ = w.Write([]byte("{}"))
		case "/auth/logout":
			logoutCalls++
		default:
			t.Errorf("unexpected request path %q", r.URL.Path)
		}
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())

	if err := client.RequestCode(context.Background(), testPhone); err != nil {
		t.Fatal(err)
	}
	if err := client.Login(context.Background(), "123456"); err != nil {
		t.Fatal(err)
	}
	creds, err := client.FetchApp(context.Background())
	if err != nil {
		t.Fatalf("FetchApp() error = %v", err)
	}
	if creds.APIID != 12345 || creds.APIHash != testHash {
		t.Fatalf("FetchApp() = %#v", creds)
	}
	if createdForm.Get("hash") != "new-create-hash" ||
		createdForm.Get("csrf_extra") != "extra-token" ||
		createdForm.Get("app_title") != "Multiposter" ||
		!shortnamePattern.MatchString(createdForm.Get("app_shortname")) ||
		createdForm.Get("app_platform") != "android" {
		t.Errorf("create form = %v", createdForm)
	}
	if appGets != 2 || createPosts != 1 || logoutCalls != 1 {
		t.Errorf("calls apps/create/logout = %d/%d/%d, want 2/1/1", appGets, createPosts, logoutCalls)
	}
}

func TestUnclearCreateRechecksAppsAndNeverCreatesTwice(t *testing.T) {
	t.Run("unclear create body re-reads created app", func(t *testing.T) {
		var appGets, createPosts int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/auth/send_password":
				_, _ = w.Write([]byte(`{"random_hash":"h"}`))
			case "/auth/login":
				_, _ = w.Write([]byte("true"))
			case "/apps":
				appGets++
				if appGets == 1 {
					_, _ = w.Write([]byte(newCreatePage))
					return
				}
				_, _ = w.Write([]byte(newConfigPage))
			case "/apps/create":
				createPosts++
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("unclear server error"))
			case "/auth/logout":
			}
		}))
		defer server.Close()
		client := newClient(server.URL, server.Client())
		if err := client.RequestCode(context.Background(), testPhone); err != nil {
			t.Fatal(err)
		}
		creds, err := client.Fetch(context.Background(), "123456")
		if err != nil {
			t.Fatalf("Fetch() error = %v", err)
		}
		if creds.APIID != 12345 || createPosts != 1 || appGets != 2 {
			t.Fatalf("creds=%+v createPosts=%d appGets=%d", creds, createPosts, appGets)
		}
	})

	t.Run("retry after 2xx create never posts create twice", func(t *testing.T) {
		var appGets, createPosts int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/auth/send_password":
				_, _ = w.Write([]byte(`{"random_hash":"h"}`))
			case "/auth/login":
				_, _ = w.Write([]byte("{}"))
			case "/apps":
				appGets++
				if appGets == 1 {
					_, _ = w.Write([]byte(newCreatePage))
					return
				}
				if appGets == 2 {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				_, _ = w.Write([]byte(newCreatePage))
			case "/apps/create":
				createPosts++
				_, _ = w.Write([]byte("{}"))
			case "/auth/logout":
			}
		}))
		defer server.Close()
		client := newClient(server.URL, server.Client())
		if err := client.RequestCode(context.Background(), testPhone); err != nil {
			t.Fatal(err)
		}
		if err := client.Login(context.Background(), "123456"); err != nil {
			t.Fatal(err)
		}
		if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("first FetchApp() = %v, want ErrLayoutChanged", err)
		}
		if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("second FetchApp() = %v, want ErrLayoutChanged", err)
		}
		if createPosts != 1 {
			t.Fatalf("createPosts = %d, want 1", createPosts)
		}
	})
}

func TestFetchCreateRefusedAndLogoutExplicitOnFailure(t *testing.T) {
	for _, test := range []struct {
		name         string
		appsBody     string
		createStatus int
		createBody   string
		wantErr      error
	}{
		{
			name:         "old create refused",
			appsBody:     `<form><input type="hidden" name="hash" value="create-hash"></form>`,
			createStatus: http.StatusOK,
			createBody:   "ERROR",
			wantErr:      ErrCreateFailed,
		},
		{
			name:         "new create refused by field",
			appsBody:     newCreatePage,
			createStatus: http.StatusBadRequest,
			createBody:   `{"text":"Short name is taken","field":"app_shortname"}`,
			wantErr:      ErrCreateFailed,
		},
		{
			name:     "malformed page",
			appsBody: `<html><title>Configuration</title></html>`,
			wantErr:  ErrLayoutChanged,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			logouts := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/auth/send_password":
					_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
				case "/auth/login":
					_, _ = w.Write([]byte("true"))
				case "/apps":
					_, _ = w.Write([]byte(test.appsBody))
				case "/apps/create":
					w.WriteHeader(test.createStatus)
					_, _ = w.Write([]byte(test.createBody))
				case "/auth/logout":
					logouts++
				}
			}))
			defer server.Close()
			client := newClient(server.URL, server.Client())
			if err := client.RequestCode(context.Background(), testPhone); err != nil {
				t.Fatal(err)
			}
			_, err := client.Fetch(context.Background(), "secret-code")
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Fetch() error = %v, want %v", err, test.wantErr)
			}
			assertDoesNotContain(t, err.Error(), testPhone, "secret-code", "secret-random-hash", testHash, "Short name is taken")
			if logouts != 0 {
				t.Errorf("logout calls before explicit Logout = %d, want 0", logouts)
			}
			client.Logout(context.Background())
			if logouts != 1 {
				t.Errorf("logout calls after explicit Logout = %d, want 1", logouts)
			}
		})
	}
}

func TestLogoutEndsSessionWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logouts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			_, _ = w.Write([]byte(`{"random_hash":"secret-random-hash"}`))
		case "/auth/login":
			_, _ = w.Write([]byte("true"))
		case "/apps":
			cancel()
			_, _ = w.Write([]byte(newCreatePage))
		case "/auth/logout":
			logouts++
		}
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())
	if err := client.RequestCode(ctx, testPhone); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Fetch(ctx, "secret-code"); err == nil {
		t.Fatal("Fetch() succeeded after cancellation")
	}
	client.Logout(ctx)
	if logouts != 1 {
		t.Errorf("logout calls = %d, want 1", logouts)
	}
}

func TestNewAndOldPageParsingVariantsAndAmbiguity(t *testing.T) {
	t.Run("2026 tolerant api_id variants", func(t *testing.T) {
		pages := []string{
			newConfigPage,
			`<form id="app_edit_form"><div class="creds">
				<div class="cred"><div class="k">API ID</div><div class="v"><span>67890</span></div></div>
				<div class="cred"><div class="k">API Hash</div><div class="v" id="api_hash_value" data-value="` + testHash + `">•••</div></div>
			</div></form>`,
			`<div class="creds">
				<div class="ro-field"><div class="k">App ID</div><div class="v"><input readonly value="67890"></div></div>
				<div class="cred"><div class="v" data-value="` + testHash + `"></div><button data-reveal="#h"></button></div>
			</div><span id="h" data-value="` + testHash + `"></span>`,
		}
		for i, page := range pages {
			parsed, err := parseAppsPage([]byte(page))
			if err != nil || parsed.credentials == nil {
				t.Fatalf("variant %d failed: %+v, err=%v", i, parsed, err)
			}
			if parsed.credentials.APIHash != testHash || parsed.credentials.APIID <= 0 {
				t.Fatalf("variant %d unexpected creds: %+v", i, parsed.credentials)
			}
		}
	})

	t.Run("ambiguous candidates never guess", func(t *testing.T) {
		ambiguousIDs := `<form id="app_edit_form"><div class="creds">
			<div class="cred"><div class="k">App api_id</div><div class="v"><span class="vv">12345</span></div></div>
			<div class="cred"><div class="k">App api_id</div><div class="v"><span class="vv">67890</span></div></div>
			<div class="cred"><div class="k">App api_hash</div><div class="v" id="api_hash_value" data-value="` + testHash + `">•••</div></div>
		</div></form>`
		if _, err := parseAppsPage([]byte(ambiguousIDs)); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("ambiguous IDs err = %v, want ErrLayoutChanged", err)
		}

		otherHash := "fedcba9876543210fedcba9876543210"
		ambiguousHashes := `<form id="app_edit_form"><div class="creds">
			<div class="cred"><div class="k">App api_id</div><div class="v"><span class="vv">12345</span></div></div>
			<div class="cred"><div class="k">App api_hash</div><div class="v" id="api_hash_value" data-value="` + testHash + `">•••</div></div>
			<div class="cred"><div class="k">App api_hash</div><div class="v" data-value="` + otherHash + `">•••</div></div>
		</div></form>`
		if _, err := parseAppsPage([]byte(ambiguousHashes)); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("ambiguous hashes err = %v, want ErrLayoutChanged", err)
		}
	})

	t.Run("existing edit form never triggers create", func(t *testing.T) {
		editWithoutCreds := `<form id="app_edit_form"><input type="hidden" name="hash" value="h"></form>`
		if _, err := parseAppsPage([]byte(editWithoutCreds)); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("editWithoutCreds err = %v, want ErrLayoutChanged", err)
		}
	})
}

func TestMalformedExistingAppPages(t *testing.T) {
	for _, test := range []struct {
		name string
		page string
	}{
		{name: "no spans", page: `<title>Configuration</title>`},
		{name: "invalid hash", page: `<title>Configuration</title><span class="form-control input-xlarge uneditable-input">123</span><span class="form-control input-xlarge uneditable-input">BAD</span>`},
		{name: "non-numeric id", page: `<title>Configuration</title><span class="form-control input-xlarge uneditable-input">nope</span><span class="form-control input-xlarge uneditable-input">` + testHash + `</span>`},
		{name: "non-positive id", page: `<title>Configuration</title><span class="form-control input-xlarge uneditable-input">0</span><span class="form-control input-xlarge uneditable-input">` + testHash + `</span>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseAppsPage([]byte(test.page))
			if !errors.Is(err, ErrLayoutChanged) {
				t.Fatalf("parseAppsPage() error = %v, want ErrLayoutChanged", err)
			}
		})
	}
}

func TestRedirectPolicy(t *testing.T) {
	t.Run("redirect on send_password is not followed", func(t *testing.T) {
		var targetCalls int
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/auth/send_password" {
				http.Redirect(w, r, "/redirect-target", http.StatusFound)
			} else if r.URL.Path == "/redirect-target" {
				targetCalls++
			}
		}))
		defer server.Close()
		client := newClient(server.URL, server.Client())
		err := client.RequestCode(context.Background(), testPhone)
		if !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("RequestCode() error = %v, want ErrLayoutChanged", err)
		}
		if targetCalls != 0 {
			t.Errorf("redirect target called %d times", targetCalls)
		}
	})

	t.Run("apps redirect to /auth means signed out", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/auth/send_password":
				_, _ = w.Write([]byte(`{"random_hash":"h"}`))
			case "/auth/login":
				_, _ = w.Write([]byte("true"))
			case "/apps":
				http.Redirect(w, r, "/auth?to=apps", http.StatusFound)
			}
		}))
		defer server.Close()
		client := newClient(server.URL, server.Client())
		if err := client.RequestCode(context.Background(), testPhone); err != nil {
			t.Fatal(err)
		}
		if err := client.Login(context.Background(), "123456"); err != nil {
			t.Fatal(err)
		}
		if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrSignedOut) {
			t.Fatalf("FetchApp() = %v, want ErrSignedOut", err)
		}
		if client.loggedIn {
			t.Error("client stayed loggedIn after ErrSignedOut")
		}
	})

	t.Run("cross-host, http downgrade and excessive redirects are rejected", func(t *testing.T) {
		for _, loc := range []string{
			"https://evil.example/apps",
			"http://my.telegram.org/apps",
		} {
			hc := &http.Client{
				Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.URL.Path == "/apps" {
						return &http.Response{
							StatusCode: http.StatusFound,
							Header:     http.Header{"Location": {loc}},
							Body:       io.NopCloser(strings.NewReader("")),
						}, nil
					}
					t.Fatalf("followed unsafe redirect to %s", req.URL.String())
					return nil, nil
				}),
			}
			client := newClient("https://my.telegram.org", hc)
			client.loggedIn = true
			if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
				t.Fatalf("redirect %q error = %v, want ErrLayoutChanged", loc, err)
			}
		}

		loopServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/apps", http.StatusFound)
		}))
		defer loopServer.Close()
		loopClient := newClient(loopServer.URL, loopServer.Client())
		loopClient.loggedIn = true
		if _, err := loopClient.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
			t.Fatalf("redirect loop error = %v, want ErrLayoutChanged", err)
		}
	})
}

func TestNetworkFailureIsDistinctFromLayoutChanged(t *testing.T) {
	hc := &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial tcp: connection refused")
		}),
	}
	client := newClient("https://my.telegram.org", hc)
	err := client.RequestCode(context.Background(), testPhone)
	if !errors.Is(err, ErrNetwork) {
		t.Fatalf("RequestCode() error = %v, want ErrNetwork", err)
	}
	if errors.Is(err, ErrLayoutChanged) {
		t.Fatal("ErrNetwork matched ErrLayoutChanged")
	}
	assertDoesNotContain(t, err.Error(), "connection refused", testPhone)
}

func TestDiagnosisContainsOnlyStructureAndLeaksNoSecrets(t *testing.T) {
	fakeSecrets := []string{
		"SECRET_PHONE_+436609876543",
		"+436609876543",
		"SECRET_CODE_918273",
		"SECRET_PASSWORD_HUNTER",
		"SECRET_RANDOM_HASH",
		"SECRET_HIDDEN_HASH",
		"SECRET_HREF_PATH",
		"SECRET_DATA_ATTR",
		"SECRET_TITLE_TEXT",
		"SECRET_SCRIPT_TOKEN",
		"SECRET_COMMENT_TEXT",
		"987654321",
		testHash,
		"deadbeefcafe1234",
		"https://evil.example",
		"data-value",
		"data-secret",
		"href",
	}
	poisonedPage := `<!DOCTYPE html><html><head><title>SECRET_TITLE_TEXT</title></head><body>
		<!-- SECRET_COMMENT_TEXT -->
		<script>var secret = "SECRET_SCRIPT_TOKEN";</script>
		<form id="app_unexpected" class="card grid-12" name="form_987654321" action="https://evil.example/SECRET_HREF_PATH">
			<input type="hidden" name="hash" value="SECRET_HIDDEN_HASH">
			<a href="https://evil.example/SECRET_HREF_PATH">SECRET_CODE_918273</a>
			<div id="api_hash_value" class="v tok_` + testHash + ` cls-987654321" data-value="` + testHash + `" data-secret="SECRET_DATA_ATTR">
				SECRET_PHONE_+436609876543 SECRET_PASSWORD_HUNTER SECRET_RANDOM_HASH deadbeefcafe1234
			</div>
			<input id="id-deadbeefcafe1234" type="text" name="phone_436609876543" value="+436609876543">
		</form>
	</body></html>`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			_, _ = w.Write([]byte(`{"random_hash":"SECRET_RANDOM_HASH"}`))
		case "/auth/login":
			_, _ = w.Write([]byte("{}"))
		case "/apps":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(poisonedPage))
		}
	}))
	defer server.Close()

	client := newClient(server.URL, server.Client())
	if err := client.RequestCode(context.Background(), testPhone); err != nil {
		t.Fatal(err)
	}
	if err := client.Login(context.Background(), "123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.FetchApp(context.Background()); !errors.Is(err, ErrLayoutChanged) {
		t.Fatalf("FetchApp() = %v, want ErrLayoutChanged", err)
	}

	diag := client.Diagnosis()
	if !strings.Contains(diag, "step=apps_get") || !strings.Contains(diag, "status=200") {
		t.Fatalf("Diagnosis() missing step/status header: %q", diag)
	}
	if !strings.Contains(diag, `<form id="app_unexpected" class="card grid-00" name="form_">`) {
		t.Fatalf("Diagnosis() missing sanitized form structure:\n%s", diag)
	}
	if !strings.Contains(diag, `<div id="api_hash_value" class="v tok_ cls-">`) {
		t.Fatalf("Diagnosis() missing sanitized div structure:\n%s", diag)
	}
	if !strings.Contains(diag, `<input id="id-" name="phone_" type="text">`) {
		t.Fatalf("Diagnosis() missing sanitized input structure:\n%s", diag)
	}
	for _, secret := range fakeSecrets {
		if strings.Contains(diag, secret) {
			t.Errorf("Diagnosis() leaked forbidden content %q:\n%s", secret, diag)
		}
	}
	if regexp.MustCompile(`[1-9]`).MatchString(strings.TrimPrefix(diag, "step=apps_get\nstatus=200")) {
		t.Errorf("Diagnosis() body retained non-zero digit:\n%s", diag)
	}
	if longHexPattern.MatchString(diag) {
		t.Errorf("Diagnosis() retained a long hex run:\n%s", diag)
	}

	client.Logout(context.Background())
	if client.Diagnosis() != "" {
		t.Errorf("Diagnosis() not cleared on Logout")
	}
}

func TestClientCanBeReusedAfterFetch(t *testing.T) {
	var sendCalls, loginCalls, logoutCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth/send_password":
			sendCalls++
			if _, err := r.Cookie("stel_token"); err == nil {
				t.Errorf("send_password received stale login cookie")
			}
			_, _ = w.Write([]byte(`{"random_hash":"request-hash"}`))
		case "/auth/login":
			loginCalls++
			http.SetCookie(w, &http.Cookie{Name: "stel_token", Value: "session", Path: "/"})
			_, _ = w.Write([]byte("true"))
		case "/apps":
			_, _ = w.Write([]byte(appPage))
		case "/auth/logout":
			logoutCalls++
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer server.Close()
	client := newClient(server.URL, server.Client())

	for range 2 {
		if err := client.RequestCode(context.Background(), testPhone); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Fetch(context.Background(), "654321"); err != nil {
			t.Fatal(err)
		}
	}
	if sendCalls != 2 || loginCalls != 2 || logoutCalls != 2 {
		t.Errorf("calls send/login/logout = %d/%d/%d, want 2/2/2", sendCalls, loginCalls, logoutCalls)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func readForm(t *testing.T, r *http.Request) url.Values {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Fatalf("ParseForm() error = %v", err)
	}
	return r.PostForm
}

func assertDoesNotContain(t *testing.T, value string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if strings.Contains(value, secret) {
			t.Errorf("error string contains a sensitive value")
		}
	}
}

func TestLabelOrderFindsCredentialsInUnknownMarkup(t *testing.T) {
	const want = 1234567
	pages := map[string]string{
		"definition list": `<dl><dt>App api_id:</dt><dd>1234567</dd><dt>App api_hash:</dt><dd>` + testHash + `</dd></dl>`,
		"attributes": `<p>api_id</p><button data-copy="1234567">Copy</button>
			<p>api_hash</p><i>••••</i><button data-value="` + testHash + `">Show</button>`,
		"inline": `<li>api_id: 1234567</li><li>api_hash: ` + testHash + `</li>`,
		"old spans inside the edit form": `<form id="app_edit_form"><input type="hidden" name="hash" value="feedfeedfeedfeedfeedfeedfeedfeed">
			<label>App api_id:</label><span class="form-control input-xlarge uneditable-input"><strong>1234567</strong></span>
			<label>App api_hash:</label><span class="form-control input-xlarge uneditable-input">` + testHash + `</span></form>`,
		"labelled row wins over another number": `<div class="creds">
			<div class="cred"><div class="k">api_id</div><div class="v">1234567</div></div>
			<div class="cred"><div class="k">Monthly users</div><div class="v">4321</div></div>
			<div class="cred"><div class="k">api_hash</div><div class="v" data-value="` + testHash + `">••••</div></div></div>`,
	}
	for name, page := range pages {
		t.Run(name, func(t *testing.T) {
			parsed, err := parseAppsPage([]byte("<html><body>" + page + "</body></html>"))
			if err != nil || parsed.credentials == nil {
				t.Fatalf("parseAppsPage() = %+v, %v, want credentials", parsed, err)
			}
			if parsed.credentials.APIID != want || parsed.credentials.APIHash != testHash {
				t.Errorf("credentials = %+v", *parsed.credentials)
			}
		})
	}
}

func TestProseOnCreatePageIsNotAnExistingEntry(t *testing.T) {
	page := `<html><body><p>Get an api_id</p><p>2026</p><form id="app_create_form" action="/apps/create">
		<input type="hidden" name="hash" value="` + testHash + `"></form></body></html>`
	parsed, err := parseAppsPage([]byte(page))
	if err != nil || parsed.createForm == nil || parsed.credentials != nil {
		t.Fatalf("parseAppsPage() = %+v, %v, want the create form", parsed, err)
	}
}

func TestDiagnosisNamesKindsWithoutContent(t *testing.T) {
	page := `<dl><dt>App api_id:</dt><dd>1234567</dd><dd data-value="` + testHash + `">••••</dd>
		<dd data-copy="` + testHash + `">PrivateTitle</dd><a href="/apps/new">x</a><a href="/apps/1234567">y</a></dl>`
	diag := buildDiagnosis("apps_get", 200, []byte(page))
	for _, want := range []string{
		"<dt> text=label-api-id", "<dd> text=id-shaped", "<dd> text=masked val=hash-shaped",
		"<dd> text=other copy=hash-shaped", "link=/apps/new", "link=/apps-other",
	} {
		if !strings.Contains(diag, want) {
			t.Errorf("diagnosis lacks %q:\n%s", want, diag)
		}
	}
	assertDoesNotContain(t, diag, "1234567", testHash, "PrivateTitle")
}

func TestDiagnosisKeepsOnlyPlainWordsOfErrors(t *testing.T) {
	diag := buildDiagnosis("apps_create", 400, []byte(
		`{"text":"Short name multiposterab12cd is already taken for +436601234567 aBcDeFgHiJk","field":"app_shortname"}`))
	if !strings.Contains(diag, "field=app_shortname") ||
		!strings.Contains(diag, "answer=Short name # is already taken for # #") {
		t.Errorf("diagnosis = %q", diag)
	}
	if plain := buildDiagnosis("apps_create", 200, []byte("ERROR")); !strings.Contains(plain, "answer=ERROR") {
		t.Errorf("diagnosis = %q", plain)
	}
	if success := buildDiagnosis("send_password", 200, []byte(`{"text":"secretword"}`)); strings.Contains(success, "secretword") {
		t.Errorf("success answer leaked: %q", success)
	}
}
