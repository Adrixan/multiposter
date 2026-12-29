package myorg

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	requestTimeout  = 30 * time.Second
	maxResponseBody = 1 << 20
	maxRedirects    = 5
	userAgent       = "Mozilla/5.0 (Linux; Android 15; Pixel 9 Pro) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36"
)

var (
	ErrBadPhone      = errors.New("myorg: phone number must be in international format")
	ErrTooManyTries  = errors.New("myorg: too many tries, wait and try again later")
	ErrCodeInvalid   = errors.New("myorg: login code is wrong or expired")
	ErrNoCodeRequest = errors.New("myorg: request a code first")
	ErrCreateFailed  = errors.New("myorg: my.telegram.org refused to create the app entry")
	ErrLayoutChanged = errors.New("myorg: my.telegram.org answered in an unexpected format")
	ErrNetwork       = errors.New("myorg: network request failed")
	ErrSignedOut     = errors.New("myorg: session is signed out")

	phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
)

type Credentials struct {
	APIID   int    `json:"api_id"`
	APIHash string `json:"api_hash"`
}

type Client struct {
	mu              sync.Mutex
	diagMu          sync.Mutex
	baseURL         *url.URL
	httpClient      *http.Client
	phone           string
	randomHash      string
	loggedIn        bool
	createSucceeded bool
	lastDiagnosis   string
}

func New() *Client {
	return newClient("https://my.telegram.org", nil)
}

func newClient(baseURL string, hc *http.Client) *Client {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		parsed = &url.URL{}
	}
	if hc == nil {
		hc = &http.Client{}
	}
	jar, _ := cookiejar.New(nil)
	hc.Jar = jar
	hc.Timeout = requestTimeout
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Client{
		baseURL:    parsed,
		httpClient: hc,
	}
}

// Diagnosis returns a privacy-safe structural summary from the last layout-changed failure, or "".
func (c *Client) Diagnosis() string {
	c.diagMu.Lock()
	defer c.diagMu.Unlock()
	return c.lastDiagnosis
}

func (c *Client) setDiagnosis(diag string) {
	c.diagMu.Lock()
	c.lastDiagnosis = diag
	c.diagMu.Unlock()
}

func (c *Client) RequestCode(ctx context.Context, phone string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(phone)
	if !phonePattern.MatchString(phone) {
		return ErrBadPhone
	}
	if c.loggedIn {
		c.logout(ctx)
	}
	c.clearSessionLocked()
	if err := c.resetJar(); err != nil {
		return ErrLayoutChanged
	}

	resp, err := c.post(ctx, "/auth/send_password", url.Values{"phone": {phone}})
	if err != nil {
		return err
	}
	if resp.status == http.StatusTooManyRequests || isRateLimitBody(resp.body) {
		return ErrTooManyTries
	}
	if isRedirectStatus(resp.status) {
		if target, ok := c.resolveRedirect(resp.location); ok && isAuthPath(target.Path) {
			return ErrSignedOut
		}
		c.setDiagnosis(buildDiagnosis("send_password", resp.status, resp.body))
		return ErrLayoutChanged
	}
	if resp.status < 200 || resp.status >= 300 {
		apiErr := parseAPIError(resp.body)
		if isRateLimitText(apiErr.Text) {
			return ErrTooManyTries
		}
		if strings.EqualFold(apiErr.Field, "phone") || looksLikeBadPhoneError(apiErr.Text) {
			return ErrBadPhone
		}
		c.setDiagnosis(buildDiagnosis("send_password", resp.status, resp.body))
		return ErrLayoutChanged
	}
	var response struct {
		RandomHash string `json:"random_hash"`
	}
	if json.Unmarshal(resp.body, &response) != nil || strings.TrimSpace(response.RandomHash) == "" {
		c.setDiagnosis(buildDiagnosis("send_password", resp.status, resp.body))
		return ErrLayoutChanged
	}
	c.phone, c.randomHash = phone, response.RandomHash
	return nil
}

// Login signs into my.telegram.org using the confirmation code and keeps the web session in memory
// so FetchApp can read or create the app entry without consuming another code on retry.
func (c *Client) Login(ctx context.Context, code string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked(ctx, code)
}

func (c *Client) loginLocked(ctx context.Context, code string) error {
	if c.phone == "" || c.randomHash == "" {
		return ErrNoCodeRequest
	}
	code = strings.TrimSpace(code)
	if code == "" || utf8.RuneCountInString(code) > 64 {
		return ErrCodeInvalid
	}
	c.setDiagnosis("")

	resp, err := c.post(ctx, "/auth/login", url.Values{
		"phone":       {c.phone},
		"random_hash": {c.randomHash},
		"password":    {code},
	})
	if err != nil {
		return err
	}
	if resp.status == http.StatusTooManyRequests || isRateLimitBody(resp.body) {
		return ErrTooManyTries
	}
	if isRedirectStatus(resp.status) {
		if target, ok := c.resolveRedirect(resp.location); ok && isAuthPath(target.Path) {
			return ErrSignedOut
		}
		c.setDiagnosis(buildDiagnosis("login", resp.status, resp.body))
		return ErrLayoutChanged
	}
	if resp.status < 200 || resp.status >= 300 {
		apiErr := parseAPIError(resp.body)
		if isRateLimitText(apiErr.Text) {
			return ErrTooManyTries
		}
		if isLoginCodeField(apiErr.Field) || looksLikeInvalidCodeError(apiErr.Text) {
			return ErrCodeInvalid
		}
		c.setDiagnosis(buildDiagnosis("login", resp.status, resp.body))
		return ErrLayoutChanged
	}

	if err := classifyLoginSuccessBody(resp.body); err != nil {
		if errors.Is(err, ErrLayoutChanged) {
			c.setDiagnosis(buildDiagnosis("login", resp.status, resp.body))
		}
		return err
	}

	c.phone, c.randomHash = "", ""
	c.loggedIn = true
	c.createSucceeded = false
	return nil
}

// FetchApp reads an existing app entry or creates one using the active my.telegram.org web session.
// It logs out and clears cookies only on success (or when the server reports the session signed out),
// keeping the session alive across retryable read/create errors.
func (c *Client) FetchApp(ctx context.Context) (Credentials, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fetchAppLocked(ctx)
}

func (c *Client) fetchAppLocked(ctx context.Context) (Credentials, error) {
	if !c.loggedIn {
		return Credentials{}, ErrSignedOut
	}
	c.setDiagnosis("")

	step := "apps_get"
	resp, err := c.getWithRedirects(ctx, step, "/apps")
	if err != nil {
		if errors.Is(err, ErrSignedOut) {
			c.clearSessionLocked()
			_ = c.resetJar()
		}
		return Credentials{}, err
	}

	parsed, err := parseAppsPage(resp.body)
	if err == nil && parsed.needsNewAppPage {
		step = "apps_new_get"
		resp, err = c.getWithRedirects(ctx, step, "/apps/new")
		if err != nil {
			if errors.Is(err, ErrSignedOut) {
				c.clearSessionLocked()
				_ = c.resetJar()
			}
			return Credentials{}, err
		}
		parsed, err = parseAppsPage(resp.body)
	}
	if err != nil {
		c.setDiagnosis(buildDiagnosis(step, resp.status, resp.body))
		return Credentials{}, ErrLayoutChanged
	}
	if parsed.credentials != nil {
		c.logoutAndClearLocked(ctx)
		return *parsed.credentials, nil
	}
	if parsed.createForm == nil || c.createSucceeded {
		c.setDiagnosis(buildDiagnosis(step, resp.status, resp.body))
		return Credentials{}, ErrLayoutChanged
	}

	createResult, err := c.submitCreateForm(ctx, parsed.createForm)
	if err != nil {
		if errors.Is(err, ErrSignedOut) {
			c.clearSessionLocked()
			_ = c.resetJar()
		}
		return Credentials{}, err
	}
	if createResult.credentials != nil {
		c.logoutAndClearLocked(ctx)
		return *createResult.credentials, nil
	}

	c.createSucceeded = true

	resp, err = c.getWithRedirects(ctx, "apps_after_create", "/apps")
	if err != nil {
		if errors.Is(err, ErrSignedOut) {
			c.clearSessionLocked()
			_ = c.resetJar()
		}
		return Credentials{}, err
	}
	parsed, err = parseAppsPage(resp.body)
	if err != nil || parsed.credentials == nil {
		c.setDiagnosis(buildDiagnosis("apps_after_create", resp.status, resp.body))
		return Credentials{}, ErrLayoutChanged
	}
	c.logoutAndClearLocked(ctx)
	return *parsed.credentials, nil
}

// Fetch completes Login and FetchApp in one call.
func (c *Client) Fetch(ctx context.Context, code string) (Credentials, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.loginLocked(ctx, code); err != nil {
		return Credentials{}, err
	}
	return c.fetchAppLocked(ctx)
}

// Logout signs out of my.telegram.org if logged in and clears all in-memory session state and cookies.
func (c *Client) Logout(ctx context.Context) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.logoutAndClearLocked(ctx)
}

type createOutcome struct {
	credentials *Credentials
}

func (c *Client) submitCreateForm(ctx context.Context, form *createAppForm) (createOutcome, error) {
	suffix, err := randomSuffix()
	if err != nil {
		return createOutcome{}, ErrLayoutChanged
	}
	values := url.Values{}
	for k, v := range form.fields {
		values.Set(k, v)
	}
	values.Set("app_title", "Multiposter")
	values.Set("app_shortname", "multiposter"+suffix)
	values.Set("app_url", "")
	values.Set("app_platform", "android")
	values.Set("app_desc", "Posts photos to my own groups")

	actionPath := "/apps/create"
	if resolved, ok := c.resolveSameHostCreateAction(form.action); ok {
		actionPath = resolved
	}

	resp, err := c.post(ctx, actionPath, values)
	if err != nil {
		return createOutcome{}, err
	}
	if resp.status == http.StatusTooManyRequests || isRateLimitBody(resp.body) {
		return createOutcome{}, ErrTooManyTries
	}
	if isRedirectStatus(resp.status) {
		target, ok := c.resolveRedirect(resp.location)
		if !ok {
			c.setDiagnosis(buildDiagnosis("apps_create", resp.status, resp.body))
			return createOutcome{}, ErrLayoutChanged
		}
		if isAuthPath(target.Path) {
			return createOutcome{}, ErrSignedOut
		}
		if target.Path == "/apps" || target.Path == "/apps/" {
			return createOutcome{}, nil
		}
		return c.recheckAppsAfterUnclearCreate(ctx, "apps_create", resp.status, resp.body, ErrLayoutChanged)
	}
	if resp.status < 200 || resp.status >= 300 {
		apiErr := parseAPIError(resp.body)
		if isRateLimitText(apiErr.Text) {
			return createOutcome{}, ErrTooManyTries
		}
		if isCreateFormField(apiErr.Field) {
			c.setDiagnosis(buildDiagnosis("apps_create", resp.status, resp.body))
			return createOutcome{}, ErrCreateFailed
		}
		fallbackErr := ErrLayoutChanged
		if resp.status >= 400 && resp.status < 500 && !looksLikeHTML(resp.body) {
			fallbackErr = ErrCreateFailed
		}
		return c.recheckAppsAfterUnclearCreate(ctx, "apps_create", resp.status, resp.body, fallbackErr)
	}
	if isClearCreateSuccessBody(resp.body) {
		return createOutcome{}, nil
	}
	// Unclear 2xx create response (e.g. old layout "ERROR" or unexpected body): re-read /apps first
	// so we reuse an already-created entry and never create twice.
	return c.recheckAppsAfterUnclearCreate(ctx, "apps_create", resp.status, resp.body, ErrCreateFailed)
}

func (c *Client) recheckAppsAfterUnclearCreate(
	ctx context.Context,
	createStep string,
	createStatus int,
	createBody []byte,
	fallbackErr error,
) (createOutcome, error) {
	recheckResp, err := c.getWithRedirects(ctx, "apps_recheck", "/apps")
	if err != nil {
		return createOutcome{}, err
	}
	recheckParsed, parseErr := parseAppsPage(recheckResp.body)
	if parseErr == nil && recheckParsed.credentials != nil {
		return createOutcome{credentials: recheckParsed.credentials}, nil
	}
	c.setDiagnosis(buildDiagnosis(createStep, createStatus, createBody))
	return createOutcome{}, fallbackErr
}

type httpResponse struct {
	status   int
	body     []byte
	location string
}

func (c *Client) getWithRedirects(ctx context.Context, step, path string) (httpResponse, error) {
	targetURL, ok := c.resolveSameOriginURL(path)
	if !ok {
		return httpResponse{}, ErrLayoutChanged
	}

	for range maxRedirects + 1 {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL.String(), nil)
		if err != nil {
			return httpResponse{}, requestError(err)
		}
		resp, err := c.do(request)
		if err != nil {
			return resp, err
		}
		if resp.status == http.StatusTooManyRequests || isRateLimitBody(resp.body) {
			return resp, ErrTooManyTries
		}
		if !isRedirectStatus(resp.status) {
			if resp.status < 200 || resp.status >= 300 {
				c.setDiagnosis(buildDiagnosis(step, resp.status, resp.body))
				return resp, ErrLayoutChanged
			}
			return resp, nil
		}
		nextURL, valid := c.resolveRedirectFrom(targetURL, resp.location)
		if !valid {
			c.setDiagnosis(buildDiagnosis(step, resp.status, resp.body))
			return resp, ErrLayoutChanged
		}
		if isAuthPath(nextURL.Path) {
			return resp, ErrSignedOut
		}
		targetURL = nextURL
	}
	c.setDiagnosis(buildDiagnosis(step, 0, nil))
	return httpResponse{}, ErrLayoutChanged
}

func (c *Client) post(ctx context.Context, path string, form url.Values) (httpResponse, error) {
	targetURL, ok := c.resolveSameOriginURL(path)
	if !ok {
		return httpResponse{}, ErrLayoutChanged
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return httpResponse{}, requestError(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("X-Requested-With", "fetch")
	return c.do(request)
}

func (c *Client) do(request *http.Request) (httpResponse, error) {
	request.Header.Set("User-Agent", userAgent)
	request.Header.Set("Accept-Language", "en")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return httpResponse{}, requestError(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBody))
	if err != nil {
		return httpResponse{status: response.StatusCode}, requestError(err)
	}
	return httpResponse{
		status:   response.StatusCode,
		body:     body,
		location: response.Header.Get("Location"),
	}, nil
}

func (c *Client) logoutAndClearLocked(ctx context.Context) {
	if c.loggedIn {
		c.logout(ctx)
	}
	c.clearSessionLocked()
	_ = c.resetJar()
}

func (c *Client) clearSessionLocked() {
	c.phone = ""
	c.randomHash = ""
	c.loggedIn = false
	c.createSucceeded = false
	c.setDiagnosis("")
}

// logout ends the my.telegram.org web session even when ctx is already
// cancelled, so a cancelled fetch does not leave a logged-in session behind.
func (c *Client) logout(ctx context.Context) {
	logoutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	targetURL, ok := c.resolveSameOriginURL("/auth/logout")
	if !ok {
		return
	}
	request, err := http.NewRequestWithContext(logoutCtx, http.MethodGet, targetURL.String(), nil)
	if err != nil {
		return
	}
	_, _ = c.do(request)
}

func (c *Client) resetJar() error {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return err
	}
	c.httpClient.Jar = jar
	return nil
}

func (c *Client) resolveSameOriginURL(raw string) (*url.URL, bool) {
	if c.baseURL == nil || c.baseURL.Host == "" {
		return nil, false
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	resolved := c.baseURL.ResolveReference(ref)
	if !c.isAllowedTarget(resolved) {
		return nil, false
	}
	return resolved, true
}

func (c *Client) resolveRedirect(location string) (*url.URL, bool) {
	return c.resolveRedirectFrom(c.baseURL, location)
}

func (c *Client) resolveRedirectFrom(base *url.URL, location string) (*url.URL, bool) {
	location = strings.TrimSpace(location)
	if location == "" || base == nil {
		return nil, false
	}
	ref, err := url.Parse(location)
	if err != nil {
		return nil, false
	}
	resolved := base.ResolveReference(ref)
	if !c.isAllowedTarget(resolved) {
		return nil, false
	}
	return resolved, true
}

func (c *Client) isAllowedTarget(target *url.URL) bool {
	if target == nil || c.baseURL == nil {
		return false
	}
	if !strings.EqualFold(target.Host, c.baseURL.Host) {
		return false
	}
	if strings.EqualFold(target.Scheme, "https") {
		return true
	}
	// Only local httptest servers use plain HTTP; production enforces HTTPS strictly.
	return strings.EqualFold(c.baseURL.Scheme, "http") &&
		strings.EqualFold(target.Scheme, "http") &&
		isLoopbackHost(c.baseURL.Hostname())
}

func (c *Client) resolveSameHostCreateAction(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	resolved, ok := c.resolveSameOriginURL(raw)
	if !ok || !strings.HasPrefix(resolved.Path, "/apps") {
		return "", false
	}
	if resolved.RawQuery != "" {
		return resolved.Path + "?" + resolved.RawQuery, true
	}
	return resolved.Path, true
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func isRedirectStatus(status int) bool {
	return status == http.StatusMovedPermanently ||
		status == http.StatusFound ||
		status == http.StatusSeeOther ||
		status == http.StatusTemporaryRedirect ||
		status == http.StatusPermanentRedirect
}

func isAuthPath(path string) bool {
	return path == "/auth" || strings.HasPrefix(path, "/auth/")
}

type apiErrorBody struct {
	Text  string `json:"text"`
	Error string `json:"error"`
	Field string `json:"field"`
	OK    *bool  `json:"ok"`
}

func parseAPIError(body []byte) apiErrorBody {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || looksLikeHTML(body) {
		return apiErrorBody{}
	}
	var parsed apiErrorBody
	if json.Unmarshal([]byte(trimmed), &parsed) == nil {
		if parsed.Text == "" {
			parsed.Text = parsed.Error
		}
		return parsed
	}
	return apiErrorBody{Text: trimmed}
}

func classifyLoginSuccessBody(body []byte) error {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "true" || trimmed == "null" || strings.EqualFold(trimmed, "ok") {
		return nil
	}
	if looksLikeHTML(body) {
		return ErrLayoutChanged
	}
	var parsed any
	if json.Unmarshal([]byte(trimmed), &parsed) == nil {
		switch v := parsed.(type) {
		case bool:
			if v {
				return nil
			}
			return ErrCodeInvalid
		case nil:
			return nil
		case map[string]any:
			var obj apiErrorBody
			_ = json.Unmarshal([]byte(trimmed), &obj)
			if obj.Text == "" {
				obj.Text = obj.Error
			}
			if isRateLimitText(obj.Text) {
				return ErrTooManyTries
			}
			if isLoginCodeField(obj.Field) || looksLikeInvalidCodeError(obj.Text) {
				return ErrCodeInvalid
			}
			if obj.OK != nil && !*obj.OK {
				return ErrCodeInvalid
			}
			if obj.Text != "" {
				return ErrLayoutChanged
			}
			return nil
		default:
			return nil
		}
	}
	if isRateLimitText(trimmed) {
		return ErrTooManyTries
	}
	return ErrCodeInvalid
}

func isClearCreateSuccessBody(body []byte) bool {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" || trimmed == "true" || trimmed == "null" {
		return true
	}
	if looksLikeHTML(body) {
		return false
	}
	var parsed map[string]any
	if json.Unmarshal([]byte(trimmed), &parsed) == nil {
		var obj apiErrorBody
		_ = json.Unmarshal([]byte(trimmed), &obj)
		if obj.Text != "" || obj.Error != "" || obj.Field != "" {
			return false
		}
		if obj.OK != nil && !*obj.OK {
			return false
		}
		return true
	}
	return false
}

func isRateLimitBody(body []byte) bool {
	if looksLikeHTML(body) {
		lower := strings.ToLower(string(body))
		return strings.Contains(lower, "too many tries") ||
			strings.Contains(lower, "too many requests") ||
			strings.Contains(lower, "try again later")
	}
	apiErr := parseAPIError(body)
	if isRateLimitText(apiErr.Text) {
		return true
	}
	return isRateLimitText(string(body))
}

func isRateLimitText(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range []string{
		"too many tries",
		"too many requests",
		"try again later",
		"rate limit",
		"flood",
	} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

func isLoginCodeField(field string) bool {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "password", "my_password", "code":
		return true
	default:
		return false
	}
}

func isCreateFormField(field string) bool {
	switch strings.ToLower(strings.TrimSpace(field)) {
	case "app_title", "app_shortname", "app_url", "app_platform", "app_desc":
		return true
	default:
		return false
	}
}

func looksLikeBadPhoneError(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "phone") || strings.Contains(lower, "number")
}

func looksLikeInvalidCodeError(text string) bool {
	lower := strings.ToLower(text)
	for _, token := range []string{"invalid", "wrong", "expired", "incorrect", "password", "code"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func looksLikeHTML(body []byte) bool {
	lower := strings.ToLower(strings.TrimSpace(string(body)))
	return strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") || strings.Contains(lower, "<body")
}

func requestError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return ErrNetwork
}

func randomSuffix() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	var suffix strings.Builder
	for range 6 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		suffix.WriteByte(alphabet[n.Int64()])
	}
	return suffix.String(), nil
}
