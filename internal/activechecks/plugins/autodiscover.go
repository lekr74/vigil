package plugins

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

const (
	autodiscoverRequestNS  = "http://schemas.microsoft.com/exchange/autodiscover/outlook/requestschema/2006"
	autodiscoverRootNS     = "http://schemas.microsoft.com/exchange/autodiscover/responseschema/2006"
	autodiscoverSettingsNS = "http://schemas.microsoft.com/exchange/autodiscover/outlook/responseschema/2006a"
	autodiscoverPath       = "/Autodiscover/Autodiscover.xml"
	autodiscoverBodyLimit  = 128 << 10
)

type AutodiscoverConfig struct {
	Username           string `json:"username"`
	Password           string `json:"password"`
	Email              string `json:"email"`
	AuthMethod         string `json:"auth_method"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
}

type AutodiscoverPlugin struct{ ipVersion string }

func NewAutodiscoverPlugin() *AutodiscoverPlugin  { return &AutodiscoverPlugin{} }
func NewAutodiscover4Plugin() *AutodiscoverPlugin { return &AutodiscoverPlugin{ipVersion: "4"} }
func NewAutodiscover6Plugin() *AutodiscoverPlugin { return &AutodiscoverPlugin{ipVersion: "6"} }
func (p *AutodiscoverPlugin) Type() string        { return "autodiscover" + p.ipVersion }
func (p *AutodiscoverPlugin) DefaultConfig() json.RawMessage {
	return json.RawMessage(`{"username":"","password":"","email":"","auth_method":"basic","timeout_seconds":30,"insecure_skip_verify":false}`)
}
func (p *AutodiscoverPlugin) Meta() activechecks.PluginMeta {
	name := "Exchange Autodiscover"
	if p.ipVersion != "" {
		name += " (IPv" + p.ipVersion + ")"
	}
	return activechecks.PluginMeta{DisplayName: name, Placeholder: "mail.example.com", ConditionHint: "AutodiscoverValid == true"}
}
func parseAutodiscoverConfig(raw json.RawMessage) (AutodiscoverConfig, error) {
	var c AutodiscoverConfig
	if len(raw) == 0 || json.Unmarshal(raw, &c) != nil {
		return c, errors.New("invalid Autodiscover configuration")
	}
	if strings.TrimSpace(c.Username) == "" || strings.ContainsAny(c.Username, ":\r\n") || c.Password == "" {
		return c, errors.New("Autodiscover username and password are required; username cannot contain colon or newline")
	}
	email, err := mail.ParseAddress(c.Email)
	if err != nil || email.Address != c.Email || email.Name != "" || !strings.Contains(c.Email, "@") {
		return c, errors.New("Autodiscover email must be a mailbox address without a display name")
	}
	if c.AuthMethod == "" {
		c.AuthMethod = "basic"
	}
	if c.AuthMethod != "basic" {
		return c, errors.New("Autodiscover auth_method must be basic; other authentication methods are not implemented")
	}
	if c.TimeoutSeconds < 0 || c.TimeoutSeconds > 120 {
		return c, errors.New("Autodiscover timeout_seconds must be zero (default) or between 1 and 120")
	}
	if c.TimeoutSeconds == 0 {
		c.TimeoutSeconds = 30
	}
	return c, nil
}
func (p *AutodiscoverPlugin) Validate(raw json.RawMessage) error {
	_, err := parseAutodiscoverConfig(raw)
	return err
}

func autodiscoverTarget(target string) (*url.URL, error) {
	if !strings.Contains(target, "://") {
		target = "https://" + target
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/" && !strings.EqualFold(u.Path, autodiscoverPath)) {
		return nil, errors.New("Autodiscover target must be an HTTPS host or its /Autodiscover/Autodiscover.xml endpoint without credentials, query or fragment")
	}
	// A bare unbracketed IPv6 literal is not a valid URL authority.
	if strings.Count(u.Host, ":") > 1 && !strings.HasPrefix(u.Host, "[") {
		return nil, errors.New("Autodiscover IPv6 target must use brackets")
	}
	u.Path, u.RawPath = autodiscoverPath, ""
	return u, nil
}

func (p *AutodiscoverPlugin) Execute(ctx context.Context, target string, raw json.RawMessage) (*activechecks.CheckResult, error) {
	cfg, err := parseAutodiscoverConfig(raw)
	if err != nil {
		return nil, err
	}
	endpoint, err := autodiscoverTarget(target)
	if err != nil {
		return nil, err
	}
	requestBody := struct {
		XMLName xml.Name `xml:"Autodiscover"`
		NS      string   `xml:"xmlns,attr"`
		Request struct {
			Email  string `xml:"EMailAddress"`
			Schema string `xml:"AcceptableResponseSchema"`
		} `xml:"Request"`
	}{NS: autodiscoverRequestNS}
	requestBody.Request.Email, requestBody.Request.Schema = cfg.Email, autodiscoverSettingsNS
	payload, err := xml.Marshal(requestBody)
	if err != nil {
		return nil, errors.New("Autodiscover request could not be encoded")
	}
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.InsecureSkipVerify, MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout}
	defer transport.CloseIdleConnections()
	network := "tcp" + p.ipVersion
	transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: timeout}).DialContext(ctx, network, addr)
	}
	client := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("Autodiscover request could not be created")
	}
	req.SetBasicAuth(cfg.Username, cfg.Password)
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("Accept", "text/xml, application/xml")
	req.Header.Set("User-Agent", "Vigil-Autodiscover-Monitor/1.0")
	start := time.Now()
	result := &activechecks.CheckResult{Timestamp: start, Status: activechecks.StatusDown, Details: map[string]any{"Stage": "transport", "Status": 0, "Connected": false, "AutodiscoverValid": false}}
	defer func() {
		result.Latency = time.Since(start)
		result.Details["ResponseTime"] = int(result.Latency.Milliseconds())
	}()
	resp, err := client.Do(req)
	if err != nil {
		// Never retain raw transport errors: they can contain server-controlled URLs.
		result.Message = "Autodiscover transport failed (DNS, connection, TLS or timeout)"
		return result, nil
	}
	defer resp.Body.Close()
	result.Details["Status"], result.Details["Connected"] = resp.StatusCode, true
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		result.Details["Stage"] = "authentication"
		result.Message = fmt.Sprintf("Autodiscover authentication rejected (HTTP %d)", resp.StatusCode)
		return result, nil
	}
	result.Details["Stage"] = "autodiscover"
	if resp.StatusCode != http.StatusOK {
		result.Message = fmt.Sprintf("Autodiscover unexpected HTTP status %d; redirects are not followed", resp.StatusCode)
		return result, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, autodiscoverBodyLimit+1))
	if err != nil {
		result.Details["Stage"] = "transport"
		result.Message = "Autodiscover response could not be read completely"
		return result, nil
	}
	if len(body) > autodiscoverBodyLimit {
		result.Message = "Autodiscover response exceeded the size limit"
		return result, nil
	}
	if err := validateAutodiscoverResponse(body); err != nil {
		result.Message = err.Error()
		return result, nil
	}
	result.Status = activechecks.StatusUp
	result.Message = "Autodiscover authenticated settings response validated"
	result.Details["AutodiscoverValid"] = true
	return result, nil
}

// Explicit namespace and structure validation prevents HTML login pages, error
// envelopes, redirects and unrelated XML with a 200 status from looking healthy.
// Namespace URIs are identifiers, never fetched. The HTTP form is specified in
// MS-OXDSCLI; the HTTPS form also appears in Microsoft's POX examples.
type autodiscoverNode struct {
	name     xml.Name
	text     string
	children []*autodiscoverNode
}

func parseAutodiscoverXML(body []byte) (*autodiscoverNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(body))
	var root *autodiscoverNode
	stack := []*autodiscoverNode{}
	nodes := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("Autodiscover returned malformed XML")
		}
		switch token := token.(type) {
		case xml.StartElement:
			nodes++
			if len(stack) >= 32 || nodes > 4096 {
				return nil, errors.New("Autodiscover XML complexity exceeded the limit")
			}
			node := &autodiscoverNode{name: token.Name}
			if len(stack) == 0 {
				if root != nil {
					return nil, errors.New("Autodiscover returned multiple XML documents")
				}
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			}
			stack = append(stack, node)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(token)) != "" {
					return nil, errors.New("Autodiscover returned unexpected text")
				}
			} else {
				stack[len(stack)-1].text += string(token)
			}
		case xml.Directive:
			return nil, errors.New("Autodiscover XML directives are not accepted")
		}
	}
	if root == nil {
		return nil, errors.New("Autodiscover returned empty XML")
	}
	return root, nil
}
func autodiscoverNamespace(got, want string) bool {
	return got == want || got == strings.Replace(want, "http://", "https://", 1)
}
func (n *autodiscoverNode) childrenNamed(name, ns string) []*autodiscoverNode {
	var found []*autodiscoverNode
	for _, child := range n.children {
		if child.name.Local == name && child.name.Space == ns {
			found = append(found, child)
		}
	}
	return found
}
func (n *autodiscoverNode) singleText(name, ns string) string {
	found := n.childrenNamed(name, ns)
	if len(found) != 1 || len(found[0].children) != 0 {
		return ""
	}
	return strings.TrimSpace(found[0].text)
}
func validateAutodiscoverResponse(body []byte) error {
	root, err := parseAutodiscoverXML(body)
	if err != nil {
		return err
	}
	if root.name.Local != "Autodiscover" || !autodiscoverNamespace(root.name.Space, autodiscoverRootNS) {
		return errors.New("Autodiscover response namespace is invalid")
	}
	// Any error or redirect in an otherwise plausible response is still a failure.
	var forbidden func(*autodiscoverNode) bool
	forbidden = func(n *autodiscoverNode) bool {
		switch strings.ToLower(n.name.Local) {
		case "error", "redirecturl", "redirectaddr":
			return true
		}
		for _, c := range n.children {
			if forbidden(c) {
				return true
			}
		}
		return false
	}
	if forbidden(root) {
		return errors.New("Autodiscover returned an error or redirect; redirects are not followed")
	}
	if len(root.children) != 1 {
		return errors.New("Autodiscover response envelope is invalid")
	}
	response := root.children[0]
	if response.name.Local != "Response" || !autodiscoverNamespace(response.name.Space, autodiscoverSettingsNS) {
		return errors.New("Autodiscover settings namespace is invalid")
	}
	ns := response.name.Space
	accounts := response.childrenNamed("Account", ns)
	if len(accounts) != 1 || accounts[0].singleText("AccountType", ns) != "email" || accounts[0].singleText("Action", ns) != "settings" {
		return errors.New("Autodiscover did not return email account settings")
	}
	for _, protocol := range accounts[0].childrenNamed("Protocol", ns) {
		if validAutodiscoverProtocol(protocol, ns) {
			return nil
		}
	}
	return errors.New("Autodiscover settings contain no valid HTTPS Exchange service endpoint")
}

func validAutodiscoverProtocol(protocol *autodiscoverNode, ns string) bool {
	kind := protocol.singleText("Type", ns)
	switch kind {
	case "EXCH", "EXPR", "EXHTTP", "WEB":
	default:
		return false
	}
	for _, name := range []string{"ASUrl", "EwsUrl"} {
		endpoint := protocol.singleText(name, ns)
		u, err := url.Parse(endpoint)
		if err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && u.Path != "" && u.Path != "/" {
			return true
		}
	}
	// WEB may wrap Internal/External Protocol settings. OWAUrl alone is not an
	// EWS endpoint and is never contacted or accepted as proof of this check.
	if kind == "WEB" {
		for _, scope := range []string{"Internal", "External"} {
			for _, group := range protocol.childrenNamed(scope, ns) {
				for _, nested := range group.childrenNamed("Protocol", ns) {
					if validAutodiscoverProtocol(nested, ns) {
						return true
					}
				}
			}
		}
	}
	return false
}
