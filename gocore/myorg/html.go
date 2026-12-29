package myorg

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var (
	apiHashPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	apiIDPattern   = regexp.MustCompile(`^[1-9][0-9]*$`)
	longHexPattern = regexp.MustCompile(`[0-9a-fA-F]{8,}`)

	plainWordPattern = regexp.MustCompile(`^(?:[A-Z]?[a-z_]{1,13}|[A-Z_]{1,14})$`)

	labelledIDPattern = regexp.MustCompile(`^[1-9][0-9]{3,9}$`)
	inlineIDPattern   = regexp.MustCompile(`(?:api|app)[_ ]id[^0-9a-z]{1,5}([1-9][0-9]{3,9})$`)
	inlineHashPattern = regexp.MustCompile(`(?:api|app)[_ ]hash[^0-9a-z]{1,5}([0-9a-f]{32})$`)
)

type parsedAppsPage struct {
	credentials     *Credentials
	createForm      *createAppForm
	needsNewAppPage bool
}

type createAppForm struct {
	action string
	fields map[string]string
}

func parseAppsPage(body []byte) (parsedAppsPage, error) {
	document, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return parsedAppsPage{}, ErrLayoutChanged
	}

	var (
		title             string
		hasEditForm       bool
		hasCredsContainer bool
		hasAPIHashNode    bool
		needsNewAppPage   bool
		oldSpans          []string
		revealTargets     = map[string]bool{}
		nodesByID         = map[string]*html.Node{}
		credsNodes        []*html.Node
		roFieldNodes      []*html.Node
		credsContainers   []*html.Node
		forms             []*html.Node
	)

	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			id := strings.TrimSpace(attribute(node, "id"))
			if id != "" {
				nodesByID[id] = node
			}
			if node.Data == "title" {
				title = strings.TrimSpace(textContent(node))
			}
			if node.Data == "form" {
				forms = append(forms, node)
				if id == "app_edit_form" {
					hasEditForm = true
				}
			}
			if id == "api_hash_value" {
				hasAPIHashNode = true
			}
			if hasClass(node, "creds") {
				hasCredsContainer = true
				credsContainers = append(credsContainers, node)
			}
			if hasClass(node, "cred") {
				credsNodes = append(credsNodes, node)
			}
			if hasClass(node, "ro-field") {
				roFieldNodes = append(roFieldNodes, node)
			}
			if reveal := strings.TrimSpace(attribute(node, "data-reveal")); strings.HasPrefix(reveal, "#") && len(reveal) > 1 {
				revealTargets[reveal[1:]] = true
			}
			if node.Data == "span" && hasAppValueClass(node) {
				oldSpans = append(oldSpans, strings.TrimSpace(textContent(node)))
			}
			if node.Data == "a" && isAppsNewHref(attribute(node, "href")) {
				needsNewAppPage = true
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(document)

	hasConfigTitle := strings.Contains(strings.ToLower(title), "configuration")
	isExistingAppPage := hasEditForm || hasCredsContainer || hasAPIHashNode || hasConfigTitle

	// Signed-in 2026 my.telegram.org pages have not been observed directly, so the exact DOM
	// placement of api_id is unknown; parse labelled rows and fallback containers tolerantly and
	// require a single unambiguous match.
	idCandidates := newCandidateSet[int]()
	hashCandidates := newCandidateSet[string]()

	addHash := func(raw string) {
		raw = strings.TrimSpace(raw)
		if apiHashPattern.MatchString(raw) {
			hashCandidates.add(raw)
		}
	}
	addID := func(raw string) {
		raw = strings.TrimSpace(raw)
		if !apiIDPattern.MatchString(raw) {
			return
		}
		parsed, parseErr := strconv.ParseInt(raw, 10, 32)
		if parseErr == nil && parsed > 0 {
			idCandidates.add(int(parsed))
		}
	}

	if hashNode := nodesByID["api_hash_value"]; hashNode != nil {
		addHash(attribute(hashNode, "data-value"))
		addHash(fieldValueText(hashNode))
	}
	for targetID := range revealTargets {
		if target := nodesByID[targetID]; target != nil {
			addHash(attribute(target, "data-value"))
		}
	}
	for _, explicitID := range []string{"api_id_value", "app_id_value"} {
		if node := nodesByID[explicitID]; node != nil {
			addID(fieldValueText(node))
			addID(attribute(node, "data-value"))
		}
	}

	var looseIDs []string
	rowNodes := make([]*html.Node, 0, len(credsNodes)+len(roFieldNodes))
	rowNodes = append(rowNodes, credsNodes...)
	rowNodes = append(rowNodes, roFieldNodes...)
	for _, row := range rowNodes {
		if hasDescendantID(row, "account_phone") {
			continue
		}
		keyNode := firstClassDescendant(row, "k")
		valNode := firstClassDescendant(row, "v")
		if valNode == nil {
			continue
		}
		key := normalizeLabel(textContent(keyNode))
		if isAPIHashLabel(key) {
			addHash(extractNodeSecretValue(valNode))
			continue
		}
		if isAPIIDLabel(key) {
			addID(extractNodeSecretValue(valNode))
			continue
		}
		if (keyNode == nil || !isNonIDLabel(key)) && isInsideAny(row, credsContainers) {
			looseIDs = append(looseIDs, extractNodeSecretValue(valNode))
		}
	}

	if editForm := nodesByID["app_edit_form"]; editForm != nil {
		collectFormExplicitID(editForm, addID)
	}
	if hasEditForm || hasConfigTitle {
		for _, span := range oldSpans {
			addID(span)
			addHash(span)
		}
	}
	if idCandidates.len() == 0 {
		for _, raw := range looseIDs {
			addID(raw)
		}
	}
	if idCandidates.len() == 0 || hashCandidates.len() == 0 {
		labelledIDs, labelledHashes := labelledValues(document)
		// Use label order only when it completes the pair, so prose on a create page is never mistaken
		// for an existing entry.
		if (idCandidates.len() > 0 || len(labelledIDs) > 0) && (hashCandidates.len() > 0 || len(labelledHashes) > 0) {
			if idCandidates.len() == 0 {
				for _, raw := range labelledIDs {
					addID(raw)
				}
			}
			if hashCandidates.len() == 0 {
				for _, raw := range labelledHashes {
					addHash(raw)
				}
			}
		}
	}

	if idCandidates.len() > 0 || hashCandidates.len() > 0 || hasEditForm || hasCredsContainer || hasAPIHashNode {
		if idCandidates.len() == 1 && hashCandidates.len() == 1 {
			return parsedAppsPage{
				credentials: &Credentials{
					APIID:   idCandidates.items[0],
					APIHash: hashCandidates.items[0],
				},
			}, nil
		}
		return parsedAppsPage{}, ErrLayoutChanged
	}

	if hasConfigTitle || len(oldSpans) >= 2 {
		if len(oldSpans) != 2 {
			return parsedAppsPage{}, ErrLayoutChanged
		}
		apiID, parseErr := strconv.ParseInt(oldSpans[0], 10, 32)
		if parseErr != nil || apiID <= 0 || !apiHashPattern.MatchString(oldSpans[1]) {
			return parsedAppsPage{}, ErrLayoutChanged
		}
		return parsedAppsPage{
			credentials: &Credentials{APIID: int(apiID), APIHash: oldSpans[1]},
		}, nil
	}

	if !isExistingAppPage {
		if form := findCreateAppForm(forms); form != nil {
			return parsedAppsPage{createForm: form}, nil
		}
		if needsNewAppPage {
			return parsedAppsPage{needsNewAppPage: true}, nil
		}
	}

	return parsedAppsPage{}, ErrLayoutChanged
}

// maxLabelDistance limits how many text or attribute values may stand between a label and its value.
const maxLabelDistance = 6

// labelledValues reads the document in order and returns the api_id and api_hash shaped values that
// follow an api_id or api_hash label, independent of tags and class names.
func labelledValues(document *html.Node) (ids, hashes []string) {
	const (
		labelNone = iota
		labelID
		labelHash
	)
	label, distance := labelNone, 0
	visit := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		lower := normalizeLabel(raw)
		isID, isHash := isAPIIDLabel(lower), isAPIHashLabel(lower)
		switch {
		case isID && isHash:
			label = labelNone
			return
		case isID:
			label, distance = labelID, 0
			if match := inlineIDPattern.FindStringSubmatch(lower); match != nil {
				ids = append(ids, match[1])
				label = labelNone
			}
			return
		case isHash:
			label, distance = labelHash, 0
			if match := inlineHashPattern.FindStringSubmatch(lower); match != nil {
				hashes = append(hashes, match[1])
				label = labelNone
			}
			return
		}
		switch {
		case label == labelID && labelledIDPattern.MatchString(raw):
			ids = append(ids, raw)
			label = labelNone
		case label == labelHash && apiHashPattern.MatchString(raw):
			hashes = append(hashes, raw)
			label = labelNone
		default:
			if distance++; distance > maxLabelDistance {
				label = labelNone
			}
		}
	}

	var walk func(*html.Node)
	walk = func(node *html.Node) {
		switch node.Type {
		case html.TextNode:
			visit(node.Data)
		case html.ElementNode:
			if node.Data == "script" || node.Data == "style" || node.Data == "svg" {
				return
			}
			visit(attribute(node, "data-value"))
			visit(attribute(node, "data-copy"))
			if node.Data == "input" && !strings.EqualFold(attribute(node, "type"), "hidden") {
				visit(attribute(node, "value"))
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(document)
	return ids, hashes
}

func findCreateAppForm(forms []*html.Node) *createAppForm {
	var fallback *html.Node
	for _, form := range forms {
		id := strings.TrimSpace(attribute(form, "id"))
		if id == "app_create_form" {
			if extracted := extractCreateAppForm(form); extracted != nil {
				return extracted
			}
			return nil
		}
		if id == "app_edit_form" || id == "my_send_form" || id == "my_login_form" {
			continue
		}
		action := strings.ToLower(strings.TrimSpace(attribute(form, "action")))
		if strings.Contains(action, "/delete") || strings.Contains(action, "/logout") ||
			strings.Contains(action, "/auth") || strings.Contains(action, "/save") {
			continue
		}
		if fallback == nil && hasHiddenHashInput(form) {
			fallback = form
		}
	}
	if fallback != nil {
		return extractCreateAppForm(fallback)
	}
	return nil
}

func hasHiddenHashInput(form *html.Node) bool {
	found := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found {
			return
		}
		if n.Type == html.ElementNode && n.Data == "input" &&
			strings.EqualFold(attribute(n, "type"), "hidden") &&
			attribute(n, "name") == "hash" &&
			strings.TrimSpace(attribute(n, "value")) != "" {
			found = true
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(form)
	return found
}

func extractCreateAppForm(form *html.Node) *createAppForm {
	fields := map[string]string{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "input":
				name := attribute(n, "name")
				if name != "" && !hasAttribute(n, "disabled") {
					inputType := strings.ToLower(strings.TrimSpace(attribute(n, "type")))
					if (inputType != "radio" && inputType != "checkbox") || hasAttribute(n, "checked") {
						fields[name] = attribute(n, "value")
					}
				}
			case "textarea":
				name := attribute(n, "name")
				if name != "" && !hasAttribute(n, "disabled") {
					fields[name] = textContent(n)
				}
			case "select":
				name := attribute(n, "name")
				if name != "" && !hasAttribute(n, "disabled") {
					if val, ok := selectedOptionValue(n); ok {
						fields[name] = val
					}
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(form)
	if strings.TrimSpace(fields["hash"]) == "" {
		return nil
	}
	return &createAppForm{
		action: strings.TrimSpace(attribute(form, "action")),
		fields: fields,
	}
}

func selectedOptionValue(selectNode *html.Node) (string, bool) {
	firstVal := ""
	hasFirst := false
	var walk func(*html.Node) (string, bool)
	walk = func(n *html.Node) (string, bool) {
		if n.Type == html.ElementNode && n.Data == "option" {
			val := attribute(n, "value")
			if val == "" {
				val = strings.TrimSpace(textContent(n))
			}
			if !hasFirst {
				firstVal = val
				hasFirst = true
			}
			if hasAttribute(n, "selected") {
				return val, true
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if val, ok := walk(child); ok {
				return val, true
			}
		}
		return "", false
	}
	if val, ok := walk(selectNode); ok {
		return val, true
	}
	return firstVal, hasFirst
}

func collectFormExplicitID(form *html.Node, addID func(string)) {
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "input" {
			name := strings.ToLower(strings.TrimSpace(attribute(n, "name")))
			if name == "api_id" || name == "app_id" {
				addID(attribute(n, "value"))
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(form)
}

func extractNodeSecretValue(node *html.Node) string {
	if dv := strings.TrimSpace(attribute(node, "data-value")); dv != "" {
		return dv
	}
	var foundAttr string
	var walkAttr func(*html.Node)
	walkAttr = func(n *html.Node) {
		if foundAttr != "" {
			return
		}
		if n.Type == html.ElementNode {
			if dv := strings.TrimSpace(attribute(n, "data-value")); dv != "" {
				foundAttr = dv
				return
			}
			if n.Data == "input" {
				if val := strings.TrimSpace(attribute(n, "value")); val != "" {
					foundAttr = val
					return
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walkAttr(child)
		}
	}
	walkAttr(node)
	if foundAttr != "" {
		return foundAttr
	}
	if val := fieldValueText(node); val != "" {
		return val
	}
	var foundCopy string
	var walkCopy func(*html.Node)
	walkCopy = func(n *html.Node) {
		if foundCopy != "" {
			return
		}
		if n.Type == html.ElementNode {
			if dc := strings.TrimSpace(attribute(n, "data-copy")); dc != "" {
				foundCopy = dc
				return
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walkCopy(child)
		}
	}
	walkCopy(node)
	return foundCopy
}

func fieldValueText(node *html.Node) string {
	if vv := firstClassDescendant(node, "vv"); vv != nil {
		return strings.TrimSpace(textContent(vv))
	}
	return strings.TrimSpace(textContentSkippingButtons(node))
}

func textContentSkippingButtons(node *html.Node) string {
	if node == nil {
		return ""
	}
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.ElementNode && (current.Data == "button" || hasClass(current, "icon-btns")) {
			return
		}
		if current.Type == html.TextNode {
			text.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return text.String()
}

func isAPIIDLabel(key string) bool {
	if key == "" {
		return false
	}
	return strings.Contains(key, "api_id") ||
		strings.Contains(key, "api id") ||
		strings.Contains(key, "app_id") ||
		strings.Contains(key, "app id")
}

func isAPIHashLabel(key string) bool {
	return strings.Contains(key, "api_hash") ||
		strings.Contains(key, "api hash") ||
		strings.Contains(key, "app hash")
}

func isNonIDLabel(key string) bool {
	for _, token := range []string{"hash", "secret", "phone", "url", "platform", "title", "name", "desc", "date", "server", "key"} {
		if strings.Contains(key, token) {
			return true
		}
	}
	return false
}

func normalizeLabel(raw string) string {
	return strings.ToLower(strings.Join(strings.Fields(raw), " "))
}

func isAppsNewHref(href string) bool {
	href = strings.TrimSpace(href)
	if href == "" {
		return false
	}
	if path, _, found := strings.Cut(href, "?"); found {
		href = path
	}
	if path, _, found := strings.Cut(href, "#"); found {
		href = path
	}
	return href == "/apps/new"
}

func isInsideAny(node *html.Node, ancestors []*html.Node) bool {
	for cur := node.Parent; cur != nil; cur = cur.Parent {
		for _, anc := range ancestors {
			if cur == anc {
				return true
			}
		}
	}
	return false
}

func hasDescendantID(node *html.Node, id string) bool {
	found := false
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if found {
			return
		}
		if cur.Type == html.ElementNode && strings.TrimSpace(attribute(cur, "id")) == id {
			found = true
			return
		}
		for child := cur.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return found
}

func firstClassDescendant(node *html.Node, className string) *html.Node {
	var found *html.Node
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if found != nil {
			return
		}
		if cur != node && cur.Type == html.ElementNode && hasClass(cur, className) {
			found = cur
			return
		}
		for child := cur.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return found
}

func hasAppValueClass(node *html.Node) bool {
	return hasClass(node, "form-control") &&
		hasClass(node, "input-xlarge") &&
		hasClass(node, "uneditable-input")
}

func hasClass(node *html.Node, target string) bool {
	for _, name := range strings.Fields(attribute(node, "class")) {
		if name == target {
			return true
		}
	}
	return false
}

func hasAttribute(node *html.Node, name string) bool {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return true
		}
	}
	return false
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func textContent(node *html.Node) string {
	if node == nil {
		return ""
	}
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(current *html.Node) {
		if current.Type == html.TextNode {
			text.WriteString(current.Data)
		}
		for child := current.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(node)
	return text.String()
}

type candidateSet[T comparable] struct {
	items []T
	seen  map[T]bool
}

func newCandidateSet[T comparable]() candidateSet[T] {
	return candidateSet[T]{seen: map[T]bool{}}
}

func (s *candidateSet[T]) add(v T) {
	if !s.seen[v] {
		s.seen[v] = true
		s.items = append(s.items, v)
	}
}

func (s *candidateSet[T]) len() int {
	return len(s.items)
}

const (
	maxDiagElements = 500
	maxDiagBytes    = 20000
	maxDiagWords    = 24
)

// buildDiagnosis creates a privacy-safe structural summary of an unexpected response.
// It keeps only the step name, HTTP status and HTML tag/id/class/name/type structure plus the kind of
// each text, value and link (such as "number" or "label-api-id"), never their content. Long hex runs and
// non-zero digits are stripped. Short error answers keep plain words only (see diagWords).
func buildDiagnosis(step string, status int, body []byte) string {
	var out strings.Builder
	fmt.Fprintf(&out, "step=%s\nstatus=%d", sanitizeDiagToken(step), status)

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		out.WriteString("\nbody=empty")
		return out.String()
	}
	if !bytes.Contains(trimmed, []byte("<")) {
		out.WriteString("\nbody=non-html")
		if status >= 300 || strings.HasPrefix(step, "apps_create") {
			out.WriteString(diagErrorAnswer(trimmed))
		}
		return out.String()
	}

	doc, err := html.Parse(bytes.NewReader(trimmed))
	if err != nil {
		out.WriteString("\nbody=unparseable-html")
		return out.String()
	}

	count := 0
	truncated := false
	var walk func(*html.Node, int)
	walk = func(n *html.Node, depth int) {
		if truncated {
			return
		}
		if n.Type == html.ElementNode {
			if count >= maxDiagElements || out.Len() >= maxDiagBytes {
				truncated = true
				return
			}
			count++
			out.WriteByte('\n')
			indent := depth
			if indent > 12 {
				indent = 12
			}
			for range indent {
				out.WriteString("  ")
			}
			tag := sanitizeDiagValue(n.Data)
			if tag == "" {
				tag = "el"
			}
			out.WriteByte('<')
			out.WriteString(tag)
			for _, key := range []string{"id", "class", "name", "type"} {
				if raw := attribute(n, key); raw != "" {
					if clean := sanitizeDiagValue(raw); clean != "" {
						out.WriteByte(' ')
						out.WriteString(key)
						out.WriteString(`="`)
						out.WriteString(clean)
						out.WriteByte('"')
					}
				}
			}
			out.WriteByte('>')
			writeDiagKinds(&out, n)
			if n.Data == "script" || n.Data == "style" || n.Data == "svg" {
				return
			}
			depth++
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child, depth)
		}
	}
	walk(doc, 0)
	if truncated {
		out.WriteString("\n...")
	}
	return out.String()
}

// writeDiagKinds appends what kind of text, value or link an element holds, without the content.
func writeDiagKinds(out *strings.Builder, n *html.Node) {
	if n.Data == "script" || n.Data == "style" {
		return
	}
	var text strings.Builder
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type == html.TextNode {
			text.WriteString(child.Data)
		}
	}
	for _, entry := range [][2]string{
		{"text", text.String()},
		{"val", attribute(n, "data-value")},
		{"copy", attribute(n, "data-copy")},
		{"input", attribute(n, "value")},
	} {
		if kind := diagKind(entry[1]); kind != "" {
			out.WriteString(" " + entry[0] + "=" + kind)
		}
	}
	for _, key := range []string{"href", "action"} {
		if raw := strings.TrimSpace(attribute(n, key)); raw != "" {
			out.WriteString(" link=" + diagLink(raw))
		}
	}
}

func diagKind(raw string) string {
	raw = strings.TrimSpace(raw)
	lower := normalizeLabel(raw)
	switch {
	case raw == "":
		return ""
	case isAPIIDLabel(lower) && isAPIHashLabel(lower):
		return "label-both"
	case isAPIIDLabel(lower):
		return "label-api-id"
	case isAPIHashLabel(lower):
		return "label-api-hash"
	case apiHashPattern.MatchString(raw):
		return "hash-shaped"
	case labelledIDPattern.MatchString(raw):
		return "id-shaped"
	case apiIDPattern.MatchString(raw):
		return "number"
	case strings.Trim(raw, "•*●·") == "":
		return "masked"
	default:
		return "other"
	}
}

func diagLink(raw string) string {
	switch raw {
	case "/apps", "/apps/new", "/apps/create", "/apps/save", "/auth", "/auth/logout":
		return raw
	}
	if strings.HasPrefix(raw, "/apps") {
		return "/apps-other"
	}
	return "other"
}

// diagErrorAnswer describes a short JSON or plain-text error answer: its field name and plain words.
func diagErrorAnswer(body []byte) string {
	parsed := parseAPIError(body)
	var out strings.Builder
	if field := diagWords(parsed.Field); field != "" {
		out.WriteString("\nfield=" + field)
	}
	if text := diagWords(parsed.Text); text != "" {
		out.WriteString("\nanswer=" + text)
	}
	return out.String()
}

// diagWords keeps ordinary words and replaces everything that could be a code, number, name with digits or
// token by "#": a word has at most 14 ASCII letters or underscores and is all lower case, all upper case or
// capitalised.
func diagWords(raw string) string {
	words := strings.Fields(raw)
	if len(words) > maxDiagWords {
		words = words[:maxDiagWords]
	}
	for i, word := range words {
		if word = strings.Trim(word, ".,:;!?()'\""); !plainWordPattern.MatchString(word) {
			word = "#"
		}
		words[i] = word
	}
	return strings.Join(words, " ")
}

func sanitizeDiagToken(raw string) string {
	clean := longHexPattern.ReplaceAllString(raw, "")
	return digitsToZero(strings.TrimSpace(clean))
}

func sanitizeDiagValue(raw string) string {
	clean := longHexPattern.ReplaceAllString(raw, "")
	clean = digitsToZero(strings.Join(strings.Fields(clean), " "))
	clean = strings.NewReplacer(`"`, "", `<`, "", `>`, "").Replace(clean)
	if len(clean) > 80 {
		clean = clean[:80]
	}
	return strings.TrimSpace(clean)
}

func digitsToZero(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			b.WriteByte('0')
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
